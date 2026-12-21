using namespace System.Windows.Automation
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'Only run on a disposable GitHub-hosted runner'
}
$install = Join-Path $env:LOCALAPPDATA 'Programs\Edict Local Studio'
$data = Join-Path $env:APPDATA 'Edict Local Studio'
$db = Join-Path $data 'edict.db'
$exe = Join-Path $install 'Edict_Local_Studio.exe'
if ((Test-Path $install) -or (Test-Path $data)) { throw 'Expected a clean profile' }
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes

function Wait-ForState($description, [scriptblock]$check) {
    Write-Host $description
    $limit = [datetime]::UtcNow.AddSeconds(30)
    do {
        Start-Sleep -Milliseconds 300
        if (& $check) { return }
    } while ([datetime]::UtcNow -lt $limit)
    throw "Timed out waiting for $description"
}

function Find-Control($root, $property, $value) {
    $condition = [PropertyCondition]::new($property, $value)
    $root.FindFirst([TreeScope]::Descendants, $condition)
}

function Invoke-Next {
    Wait-ForState 'Enabled wizard button' { $next.Current.IsEnabled }
    $next.GetCurrentPattern([InvokePattern]::Pattern).Invoke()
    Start-Sleep -Milliseconds 500
}

function Invoke-Setup {
    $setup = Start-Process "$PSScriptRoot\..\..\bin\Edict_Local_Studio-amd64-installer.exe" -PassThru
    Wait-ForState 'Welcome page' { $setup.Refresh(); $setup.MainWindowHandle -ne 0 }
    $window = [AutomationElement]::FromHandle($setup.MainWindowHandle)
    $next = Find-Control $window ([AutomationElement]::AutomationIdProperty) '1'
    Invoke-Next
    $box = Find-Control $window ([AutomationElement]::ControlTypeProperty) ([ControlType]::CheckBox)
    if (!$box -or $next.Current.IsEnabled) { throw 'License consent was not required' }
    $box.GetCurrentPattern([TogglePattern]::Pattern).Toggle()
    Invoke-Next
    Invoke-Next
    $directory = Find-Control $window ([AutomationElement]::ControlTypeProperty) ([ControlType]::Edit)
    if (!$directory -or $directory.GetCurrentPattern([ValuePattern]::Pattern).Current.Value -ne $install) {
        throw 'Unexpected install destination'
    }
    Invoke-Next
    $message = Find-Control $window ([AutomationElement]::ControlTypeProperty) ([ControlType]::Window)
    if (!$message) { throw 'Missing environment check' }
    $labels = $message.FindAll([TreeScope]::Descendants, [Condition]::TrueCondition) |
        ForEach-Object { $_.Current.Name }
    Write-Host ($labels -join ' ')
    if (($labels -join ' ') -notmatch '(?s)WebView2 .+ KB') { throw 'Environment check failed' }
    $ok = Find-Control $message ([AutomationElement]::AutomationIdProperty) '1'
    $ok.GetCurrentPattern([InvokePattern]::Pattern).Invoke()
    Wait-ForState 'Installer files' { Test-Path "$install\uninstall.exe" }
    Invoke-Next
    Invoke-Next
    if (!$setup.WaitForExit(15000) -or $setup.ExitCode) { throw 'Setup failed' }
    foreach ($file in @($exe, "$install\Edict-agreement.txt", "$install\Edict-third-party.txt")) {
        if (!(Test-Path $file)) { throw "Missing $file" }
    }
}

Invoke-Setup
$app = Start-Process $exe -PassThru
Wait-ForState 'First launch and database creation' {
    $app.Refresh()
    $app.MainWindowTitle -eq 'Edict Local Studio' -and (Test-Path $db)
}
if (!$app.CloseMainWindow() -or !$app.WaitForExit(15000) -or $app.ExitCode) { throw 'App close failed' }
$hash = (Get-FileHash $db).Hash
Invoke-Setup
if ((Get-FileHash $db).Hash -ne $hash) { throw 'Database changed during reinstall' }
$uninstall = Start-Process "$install\uninstall.exe" -ArgumentList '/S' -Wait -PassThru
if ($uninstall.ExitCode -or (Test-Path $exe) -or (Test-Path "$install\uninstall.exe")) {
    throw 'Uninstall failed'
}
if ((Get-FileHash $db).Hash -ne $hash) { throw 'Database changed during uninstall' }
Write-Host 'Interactive setup, launch, same-version reinstall and uninstall passed'
