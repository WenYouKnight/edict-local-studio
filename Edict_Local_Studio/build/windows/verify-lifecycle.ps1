$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'Only run on a disposable GitHub-hosted runner'
}
$install = Join-Path $env:LOCALAPPDATA 'Programs\Edict Local Studio'
$data = Join-Path $env:APPDATA 'Edict Local Studio'
$db = Join-Path $data 'edict.db'
$exe = Join-Path $install 'Edict_Local_Studio.exe'
if ((Test-Path $install) -or (Test-Path $data)) { throw 'Expected a clean profile' }
Add-Type @'
using System;
using System.Runtime.InteropServices;
using System.Text;
public static class Wizard {
    [DllImport("user32.dll")] public static extern IntPtr GetDlgItem(IntPtr parent, int id);
    [DllImport("user32.dll")] public static extern IntPtr GetLastActivePopup(IntPtr owner);
    [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr hwnd);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr hwnd);
    [DllImport("user32.dll")] static extern int GetWindowLong(IntPtr hwnd, int index);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr hwnd, int msg, int w, int l);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int SendMessage(IntPtr hwnd, int msg, int w, StringBuilder l);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string title);
    public static IntPtr Child(IntPtr parent, string cls) {
        if (parent == IntPtr.Zero) throw new Exception("Missing parent for " + cls);
        IntPtr h = IntPtr.Zero;
        while ((h = FindWindowEx(parent, h, cls, null)) != IntPtr.Zero) {
            if (!IsWindowVisible(h)) continue;
            if (cls == "Button" && (GetWindowLong(h, -16) & 15) != 3) continue;
            return h;
        }
        throw new Exception("Missing visible " + cls);
    }
    public static string Text(IntPtr h) {
        var s = new StringBuilder(1024);
        SendMessage(h, 13, s.Capacity, s);
        return s.ToString();
    }
    public static void Click(IntPtr h) {
        if (!IsWindowEnabled(h) || !PostMessage(h, 0xF5, 0, 0)) throw new Exception("Cannot click button");
    }
    [DllImport("user32.dll", EntryPoint="PostMessageW")]
    public static extern bool PostCommand(IntPtr hwnd, int msg, int w, IntPtr control);
    public static void Confirm(IntPtr dialog) {
        var button = FindWindowEx(dialog, IntPtr.Zero, "Button", null);
        if (button == IntPtr.Zero || FindWindowEx(dialog, button, "Button", null) != IntPtr.Zero)
            throw new Exception("Expected a single confirmation button");
        Console.WriteLine("Confirming: " + Text(button));
        Click(button);
    }
}
'@

function Wait-ForState($description, [scriptblock]$check) {
    Write-Host $description
    $limit = [datetime]::UtcNow.AddSeconds(30)
    do {
        Start-Sleep -Milliseconds 300
        if (& $check) { return }
    } while ([datetime]::UtcNow -lt $limit)
    throw "Timed out waiting for $description"
}

function Invoke-Next {
    Wait-ForState 'Enabled wizard button' { [Wizard]::IsWindowEnabled($next) }
    Write-Host ([Wizard]::Text($next))
    [Wizard]::Click($next)
    Start-Sleep -Milliseconds 500
}

function Invoke-Setup($bin, $version) {
    Write-Host "Installing $version"
    $setup = Start-Process "$bin\Edict_Local_Studio-amd64-installer.exe" -PassThru
    Wait-ForState 'Welcome page' { $setup.Refresh(); $setup.MainWindowHandle -ne 0 }
    $window = $setup.MainWindowHandle
    $next = [Wizard]::GetDlgItem($window, 1)
    Invoke-Next
    $box = [Wizard]::Child([Wizard]::Child($window, '#32770'), 'Button')
    if ([Wizard]::IsWindowEnabled($next)) { throw 'License consent was not required' }
    [Wizard]::Click($box)
    Invoke-Next
    Invoke-Next
    $directory = [Wizard]::Child([Wizard]::Child($window, '#32770'), 'Edit')
    if ([Wizard]::Text($directory) -ne $install) {
        throw 'Unexpected install destination'
    }
    Invoke-Next
    Wait-ForState 'Environment check' { [Wizard]::GetLastActivePopup($window) -ne $window }
    $message = [Wizard]::GetLastActivePopup($window)
    $label = [Wizard]::Text([Wizard]::GetDlgItem($message, 65535))
    Write-Host $label
    if ($label -notmatch '(?s)WebView2 .+ KB') { throw 'Environment check failed' }
    [Wizard]::Confirm($message)
    Wait-ForState 'Environment dialog closed' { [Wizard]::GetLastActivePopup($window) -ne $message }
    Wait-ForState 'Installer files' { Test-Path "$install\uninstall.exe" }
    Invoke-Next
    Invoke-Next
    if (!$setup.WaitForExit(3000)) {
        $caption = [Wizard]::Text($next)
        Write-Host "Remaining page: $caption"
        if ($caption -eq '&Finish' -and [Wizard]::GetLastActivePopup($window) -eq $window) {
            if (![Wizard]::PostCommand($window, 0x111, 1, $next)) { throw 'Finish command failed' }
            if (!$setup.WaitForExit(3000)) { $setup.CloseMainWindow() | Out-Null }
        }
        if (!$setup.WaitForExit(30000)) {
            $popup = [Wizard]::GetLastActivePopup($window)
            throw "Setup still running: $([Wizard]::Text($popup)) $([Wizard]::Text([Wizard]::GetDlgItem($popup,65535)))"
        }
    }
    if ($setup.ExitCode) { throw "Setup exited with $($setup.ExitCode)" }
    foreach ($file in @($exe, "$install\Edict-agreement.txt", "$install\Edict-third-party.txt")) {
        if (!(Test-Path $file)) { throw "Missing $file" }
    }
    $key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\WenYouKnightEdict Local Studio'
    if ((Get-ItemPropertyValue $key DisplayVersion) -ne $version) { throw 'Wrong registered version' }
    if ((Get-FileHash $exe).Hash -ne (Get-FileHash "$bin\Edict_Local_Studio.exe").Hash) {
        throw 'Installed executable differs from build'
    }
}

function Test-Launch {
    $app = Start-Process $exe -PassThru
    Wait-ForState 'Application window and database' {
        $app.Refresh()
        $app.MainWindowTitle -eq 'Edict Local Studio' -and (Test-Path $db)
    }
    if (!$app.CloseMainWindow() -or !$app.WaitForExit(15000) -or $app.ExitCode) { throw 'App close failed' }
}
$current = "$PSScriptRoot\..\..\bin"
$version = [version](Get-Item "$current\Edict_Local_Studio-amd64-installer.exe").VersionInfo.ProductVersion
if ($version -le [version]'0.6.1') { throw 'Expected an upgrade from 0.6.1' }
Invoke-Setup "$env:GITHUB_WORKSPACE\baseline\Edict_Local_Studio\bin" '0.6.1'
Test-Launch
$hash = (Get-FileHash $db).Hash
$legacy = $db
$drive = Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' | Where-Object DeviceID -ne 'C:' | Sort-Object DeviceID | Select-Object -First 1
if (!$drive) { throw 'Missing secondary local disk' }
$install = Join-Path ($drive.DeviceID + '\') 'Edict Local Studio'
$exe = Join-Path $install 'Edict_Local_Studio.exe'
$db = Join-Path $install 'data\edict.db'
Invoke-Setup $current $version.ToString()
Test-Launch
if ((Get-FileHash $legacy).Hash -ne $hash) { throw 'Legacy database changed during upgrade' }
if (!(Test-Path "$install\data\webview\*")) { throw 'Missing local WebView2 profile' }
Test-Launch
$hash = (Get-FileHash $db).Hash
Invoke-Setup $current $version.ToString()
if ((Get-FileHash $db).Hash -ne $hash) { throw 'Database changed during reinstall' }
$uninstall = Start-Process "$install\uninstall.exe" -ArgumentList '/S' -Wait -PassThru
if ($uninstall.ExitCode -or (Test-Path $exe) -or (Test-Path "$install\uninstall.exe")) {
    throw 'Uninstall failed'
}
if ((Get-FileHash $db).Hash -ne $hash) { throw 'Database changed during uninstall' }
Write-Host "Setup, 0.6.1 to $version upgrade, relaunch, reinstall and uninstall passed"
