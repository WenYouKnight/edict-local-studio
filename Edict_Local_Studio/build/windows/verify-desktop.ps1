param(
    [Parameter(Mandatory)][string]$OutputDirectory,
    [Parameter(Mandatory)][ValidateSet('10','11')][string]$Windows
)
$ErrorActionPreference = 'Stop'
Add-Type @'
using System;
using System.Runtime.InteropServices;
using System.Text;
public static class DesktopProbe {
    delegate bool Callback(IntPtr h, IntPtr data);
    [DllImport("user32.dll")] static extern bool EnumThreadWindows(int tid, Callback cb, IntPtr data);
    [DllImport("user32.dll", CharSet=CharSet.Unicode, ExactSpelling=true)] static extern int GetWindowTextW(IntPtr h, StringBuilder title, int length);
    [DllImport("user32.dll")] static extern bool IsHungAppWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern bool PostMessageW(IntPtr h, int msg, int w, int l);
    public static IntPtr Find(int tid) {
        IntPtr window = IntPtr.Zero;
        EnumThreadWindows(tid, (h,d) => {
            var title = new StringBuilder(256);
            GetWindowTextW(h, title, title.Capacity);
            if (title.ToString() != "Edict Local Studio" || IsHungAppWindow(h)) return true;
            window = h;
            return false;
        }, IntPtr.Zero);
        return window;
    }
}
'@
$system = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
$build = [int]$system.CurrentBuild
if ($system.InstallationType -ne 'Client' -or $build -lt 10240 -or
    (($Windows -eq '11') -ne ($build -ge 22000))) {
    throw "Expected Windows $Windows desktop, got $($system.InstallationType) build $build"
}
$exe = Get-Item -LiteralPath (Join-Path $OutputDirectory 'Edict_Local_Studio.exe')
$profileDir = New-Item -ItemType Directory -Path (Join-Path $exe.DirectoryName ("desktop-" + [guid]::NewGuid()))
$exe = Copy-Item -LiteralPath $exe.FullName -Destination $profileDir.FullName -PassThru
$envOverride = @{
    APPDATA = $profileDir.FullName
    LOCALAPPDATA = $profileDir.FullName
    WEBVIEW2_USER_DATA_FOLDER = (Join-Path $profileDir.FullName 'WebView')
}
$db = Join-Path $profileDir.FullName 'data\edict.db'
foreach ($attempt in 1,2) {
    $app = Start-Process -FilePath $exe.FullName -WorkingDirectory $profileDir.FullName -WindowStyle Hidden -Environment $envOverride -PassThru
    try {
        $deadline = [datetime]::UtcNow.AddSeconds(40)
        do {
            Start-Sleep -Milliseconds 500
            $app.Refresh()
            if ($app.HasExited) { throw "Early exit $($app.ExitCode)" }
            $web = Get-CimInstance Win32_Process -Filter "ParentProcessId=$($app.Id) AND Name='msedgewebview2.exe'"
            foreach ($thread in $app.Threads) {
                $window = [DesktopProbe]::Find($thread.Id)
                if ($window -ne [IntPtr]::Zero) { break }
            }
            $ready = $web -and $window -ne [IntPtr]::Zero -and (Test-Path -LiteralPath $db)
        } until ($ready -or [datetime]::UtcNow -gt $deadline)
        Write-Host "Window=$window WebView2=$($web.ProcessId) Database=$(Test-Path -LiteralPath $db)"
        if (!$ready) { throw 'Missing responsive window, WebView2 or database' }
        if (!(Test-Path "$profileDir\data\webview\*") -or (Test-Path "$profileDir\WebView") -or (Test-Path "$profileDir\Edict Local Studio")) {
            throw 'Unexpected WebView2 or database storage location'
        }
        if (![DesktopProbe]::PostMessageW($window,16,0,0) -or !$app.WaitForExit(15000) -or $app.ExitCode) { throw 'Shutdown failed' }
        if ((Get-Item -LiteralPath $db).Length -eq 0) { throw 'Empty database' }
        Write-Host "Windows $Windows build $build launch $attempt passed"
    } finally {
        if (!$app.HasExited) { $app.Kill() }
        $app.Dispose()
    }
}
