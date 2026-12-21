param([string]$OutputDirectory = "$PSScriptRoot/../../bin")
$ErrorActionPreference = 'Stop'
$file = Get-Item -LiteralPath (Join-Path $OutputDirectory 'Edict_Local_Studio-amd64-installer.exe')
$hash = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash
$receipt = Get-Content -Raw -LiteralPath "$($file.FullName).sha256"
if (!$receipt -or $receipt.TrimEnd() -cne "$hash  $($file.Name)") {
    throw 'Installer checksum mismatch'
}
$info = (Get-Content -Raw -LiteralPath "$PSScriptRoot/info.json" | ConvertFrom-Json).info.'0409'
if ($file.VersionInfo.ProductName -ne $info.ProductName -or $file.VersionInfo.ProductVersion -ne $info.ProductVersion) {
    throw 'Unexpected installer name or version'
}

# NSIS must reject unattended installation before creating the target directory.
$probe = Join-Path ([IO.Path]::GetTempPath()) ("edict-consent-" + [guid]::NewGuid())
$proc = Start-Process -FilePath $file.FullName -ArgumentList "/S /D=$probe" -PassThru -WindowStyle Hidden
try {
    if (!$proc.WaitForExit(15000)) {
        $proc.Kill()
        $proc.WaitForExit()
        throw 'Unexpected unattended installer prompt'
    }
    if ($proc.ExitCode -ne 1 -or (Test-Path -LiteralPath $probe)) {
        throw "Silent installation was not rejected cleanly. Check $probe"
    }
} finally {
    $proc.Dispose()
}
Write-Output "Verified $($info.ProductName) $($info.ProductVersion), SHA256 $hash, silent install rejected"
