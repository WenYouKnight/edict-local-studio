# Only invoked from the interactive directory page, after agreement.
!define WEBVIEW_URL "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
!define WEBVIEW_PS '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command'
Var WebViewVersion
Var WebViewReceipt

Function ReadWebViewVersion
    SetRegView 32
    StrCpy $WebViewVersion ""
    ReadRegStr $WebViewVersion HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
    ${If} $WebViewVersion == ""
    ${OrIf} $WebViewVersion == "0.0.0.0"
        ReadRegStr $WebViewVersion HKCU "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
    ${EndIf}
    StrCmp $WebViewVersion "0.0.0.0" 0 +2
    StrCpy $WebViewVersion ""
FunctionEnd

# Return the signed file version and digest. Never interpolate user paths into PowerShell.
Function VerifyWebView
    nsExec::ExecToStack /TIMEOUT=60000 `${WEBVIEW_PS} "$$ErrorActionPreference = 'Stop'; $$p = (Get-Item -LiteralPath .\MicrosoftEdgeWebview2Setup.exe); $$s = Get-AuthenticodeSignature -LiteralPath $$p.FullName; if ($$s.Status -ne 0 -or $$s.SignerCertificate.GetNameInfo(0,$$false) -ne 'Microsoft Corporation') {exit 1}; $$v = $$p.VersionInfo.FileVersion; if ($$v -notmatch '^[0-9.]+$$') {exit 2}; Write-Output $$v; Write-Output (Get-FileHash -Algorithm SHA256 -LiteralPath $$p.FullName).Hash"`
    Pop $R0
    Pop $R1
    StrCmp $R0 "0" +2
    StrCpy $R1 ""
FunctionEnd

Function RequireWebView
    Call ReadWebViewVersion
    StrCmp $WebViewVersion "" 0 ready
    MessageBox MB_YESNOCANCEL|MB_DEFBUTTON3 "桌面界面需要 Microsoft Edge WebView2 Evergreen x64。$\r$\n是否从微软下载当前版引导程序并验证签名？下载后会再次询问是否安装。$\r$\n${WEBVIEW_URL}$\r$\n是：下载并验证。否：打开微软手动下载页。取消：停止。" IDYES download IDNO manual
    Abort
    manual:
        ExecShell "open" "https://developer.microsoft.com/microsoft-edge/webview2/"
        MessageBox MB_OK "可使用微软提供的 x64 离线安装程序。安装后点击下一步重新检测。"
        Abort
    download:
        InitPluginsDir
        SetOutPath "$PLUGINSDIR"
        Delete "$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe"
        nsExec::ExecToStack /TIMEOUT=90000 `${WEBVIEW_PS} "$$ErrorActionPreference = 'Stop'; [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12; Invoke-WebRequest -UseBasicParsing -TimeoutSec 60 -Uri '${WEBVIEW_URL}' -OutFile .\MicrosoftEdgeWebview2Setup.exe"`
        Pop $R0
        Pop $R1
        StrCmp $R0 "0" verify
        MessageBox MB_OK "微软引导程序下载失败。请检查网络和 PowerShell 可用性，或选择手动安装。"
        Goto stop
    verify:
        Call VerifyWebView
        StrCmp $R1 "" invalid
        StrCpy $WebViewReceipt $R1
        MessageBox MB_YESNO|MB_DEFBUTTON2 "微软签名验证通过。引导程序版本和 SHA-256：$\r$\n$WebViewReceipt$\r$\n是否允许微软引导程序联网下载并为当前用户安装 WebView2？" IDYES install
        Goto stop
    install:
        Call VerifyWebView
        StrCmp $R1 $WebViewReceipt 0 invalid
        ClearErrors
        ExecWait '"$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" /install' $R0
        IfErrors failed
        StrCmp $R0 "0" 0 failed
        Call ReadWebViewVersion
        StrCmp $WebViewVersion "" failed
        Delete "$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe"
        Goto ready
    invalid:
        MessageBox MB_OK "无法验证微软签名或文件已变化，已停止。请检查网络和系统证书后重试。"
        Goto stop
    failed:
        MessageBox MB_OK "安装被取消、失败或尚未检测到 WebView2。请重新检测或手动安装。"
    stop:
        Delete "$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe"
        Abort
    ready:
FunctionEnd
