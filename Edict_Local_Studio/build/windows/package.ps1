param([string]$OutputDirectory = "$PSScriptRoot/../../bin")
$ErrorActionPreference = 'Stop'
Set-Location (Resolve-Path "$PSScriptRoot/../..")
$compiler = Get-Command makensis.exe -ErrorAction SilentlyContinue
if (!$compiler) { $compiler = Get-Command "${env:ProgramFiles(x86)}\NSIS\makensis.exe" -ErrorAction SilentlyContinue }
if (!$compiler) { throw '请安装 NSIS 3 并将 makensis.exe 加入 PATH。' }
if ((go env GOARCH) -ne 'amd64' -or (go env GOOS) -ne 'windows') { throw '需要 Windows x64 构建环境。' }
$outputDir = (New-Item -ItemType Directory -Force -Path $OutputDirectory).FullName
$binary = Join-Path $outputDir 'Edict_Local_Studio.exe'
$installerPath = Join-Path $outputDir 'Edict_Local_Studio-amd64-installer.exe'
$noticePath = Join-Path $outputDir 'third-party.txt'
Push-Location frontend
try {
    npm ci
    if ($LASTEXITCODE) { throw 'npm ci failed' }
    npm run build
    if ($LASTEXITCODE) { throw 'frontend build failed' }
} finally { Pop-Location }
$wails = Get-Command wails3.exe -ErrorAction SilentlyContinue
if (!$wails) { $wails = Get-Command (Join-Path (go env GOPATH) 'bin/wails3.exe') }
$resource = Join-Path (Get-Location) 'wails_windows_amd64.syso'
if (Test-Path -LiteralPath $resource) { throw "Existing build resource: $resource" }
try {
    & $wails.Source generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest -info build/windows/info.json -out $resource
    if ($LASTEXITCODE -or !(Test-Path -LiteralPath $resource)) { throw 'Windows resource generation failed' }
    go build -trimpath -tags production -ldflags '-s -w -H windowsgui' -o $binary .
    if ($LASTEXITCODE) { throw 'go build failed' }
} finally {
    if (Test-Path -LiteralPath $resource) { Remove-Item -LiteralPath $resource }
}

$notices = [System.Collections.Generic.List[string]]::new()
$notices.Add((Get-Content -Raw -Encoding utf8 build/windows/nsis/privacy.txt))
$notices.Add((Get-Content -Raw -Encoding utf8 'frontend/Inter Font License.txt'))
$notices.Add((Get-Content -Raw -Encoding utf8 (Join-Path (go env GOROOT) 'LICENSE')))
$modules = go list -tags production -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Dir}}{{end}}{{end}}' .
if ($LASTEXITCODE) { throw 'go list failed' }
$roots = @($modules | Where-Object { $_ } | Sort-Object -Unique)
$packages = npm --prefix frontend ls --omit=dev --all --parseable
if ($LASTEXITCODE) { throw 'npm ls failed' }
$roots += @($packages | Select-Object -Skip 1)
foreach ($root in $roots) {
    if ($root -like '*\node_modules\@wailsio\runtime') {
        $wails = go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3
        $notices.Add('@wailsio/runtime')
        $notices.Add((Get-Content -Raw -Encoding utf8 (Join-Path $wails 'LICENSE')))
        continue
    }
    $licenses = Get-ChildItem -LiteralPath $root -File | Where-Object { $_.Name -match '^(LICENSE|LICENCE|COPYING|NOTICE)([.-].*)?$' }
    if (!$licenses) { throw "请人工补齐第三方许可 $root" }
    $notices.Add((Split-Path $root -Leaf))
    foreach ($file in $licenses) { $notices.Add((Get-Content -LiteralPath $file.FullName -Raw -Encoding utf8)) }
}
[IO.File]::WriteAllText($noticePath,($notices -join [Environment]::NewLine),[Text.Encoding]::Unicode)
& $compiler.Source /INPUTCHARSET UTF8 "/DARG_WAILS_AMD64_BINARY=$binary" "/DNOTICE_PATH=$noticePath" "/DINSTALLER_PATH=$installerPath" build/windows/nsis/project.nsi
if ($LASTEXITCODE) { throw 'NSIS failed' }
$installer = Get-Item -LiteralPath $installerPath
$hash = Get-FileHash $installer.FullName -Algorithm SHA256
"$($hash.Hash)  $($installer.Name)" | Set-Content "$($installer.FullName).sha256" -Encoding ascii
Write-Output $installer.FullName
