Unicode true

####
## Please note: Template replacements don't work in this file. They are provided with default defines like
## mentioned underneath.
## If the keyword is not defined, "wails_tools.nsh" will populate them.
## If they are defined here, "wails_tools.nsh" will not touch them. This allows you to use this project.nsi manually
## from outside of Wails for debugging and development of the installer.
## 
## For development first make a wails nsis build to populate the "wails_tools.nsh":
## > wails build --target windows/amd64 --nsis
## Then you can call makensis on this file with specifying the path to your binary:
## For a AMD64 only installer:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app.exe
## For a ARM64 only installer:
## > makensis -DARG_WAILS_ARM64_BINARY=..\..\bin\app.exe
## For a installer with both architectures:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app-amd64.exe -DARG_WAILS_ARM64_BINARY=..\..\bin\app-arm64.exe
####
## The following information is taken from the wails_tools.nsh file, but they can be overwritten here.
####
## !define INFO_PROJECTNAME    "my-project" # Default "Edict_Local_Studio"
## !define INFO_COMPANYNAME    "My Company" # Default "WenYouKnight"
## !define INFO_PRODUCTNAME    "My Product Name" # Default "Edict Local Studio"
## !define INFO_PRODUCTVERSION "1.0.0"     # Default "0.1.0"
## !define INFO_COPYRIGHT      "(c) Now, My Company" # Default "© 2026, My Company"
###
## !define PRODUCT_EXECUTABLE  "Application.exe"      # Default "${INFO_PROJECTNAME}.exe"
## !define UNINST_KEY_NAME     "UninstKeyInRegistry"  # Default "${INFO_COMPANYNAME}${INFO_PRODUCTNAME}"
####
## !define REQUEST_EXECUTION_LEVEL "admin"            # Default "admin"  see also https://nsis.sourceforge.io/Docs/Chapter4.html
## !define WAILS_INSTALL_SCOPE     "user"             # Default "machine" - set to "user" for per-user install ($LOCALAPPDATA) without UAC prompt
####
## Include the wails tools
####
!define WAILS_INSTALL_SCOPE "user"
!define INFO_PRODUCTVERSION "0.6.16"
!define INFO_COPYRIGHT "© 2026 Edict Local Studio contributors"
!define WAILS_WIN10_REQUIRED "需要 Windows 10 或更高版本。"
!define WAILS_ARCHITECTURE_NOT_SUPPORTED "此安装包仅支持 Windows x64。"
!include "wails_tools.nsh"
!ifndef INSTALLER_PATH
    !define INSTALLER_PATH "..\..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe"
!endif
!ifndef NOTICE_PATH
    !define NOTICE_PATH "..\..\..\bin\third-party.txt"
!endif

# The version information for this two must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

# Enable HiDPI support. https://nsis.sourceforge.io/Reference/ManifestDPIAware
ManifestDPIAware true

!include "MUI.nsh"
!include "FileFunc.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
# !define MUI_WELCOMEFINISHPAGE_BITMAP "resources\leftimage.bmp" #Include this to add a bitmap on the left side of the Welcome Page. Must be a size of 164x314
!define MUI_FINISHPAGE_NOAUTOCLOSE # Wait on the INSTFILES page so the user can take a look into the details of the installation steps
!define MUI_ABORTWARNING # This will warn the user if they exit from the installer.
!define MUI_WELCOMEPAGE_TEXT "Edict Local Studio ${INFO_PRODUCTVERSION} 预览版$\r$\n发布者：${INFO_COMPANYNAME}$\r$\n系统：Windows 10 或 11 x64，需 WebView2。$\r$\n$\r$\n仅为当前用户安装。请先关闭正在运行的旧版本。"

!insertmacro MUI_PAGE_WELCOME # Welcome to the installer page.
!define MUI_LICENSEPAGE_CHECKBOX
!insertmacro MUI_PAGE_LICENSE "agreement.txt"
!define MUI_LICENSEPAGE_TEXT_TOP "请阅读本地隐私说明和第三方许可。"
!define MUI_LICENSEPAGE_BUTTON "下一步"
!insertmacro MUI_PAGE_LICENSE "${NOTICE_PATH}"
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE CheckEnvironment
!insertmacro MUI_PAGE_DIRECTORY # In which folder install page.
!insertmacro MUI_PAGE_INSTFILES # Installing page.
!insertmacro MUI_PAGE_FINISH # Finished installation page.

!define MUI_UNCONFIRMPAGE_TEXT_TOP "将卸载 Edict Local Studio，保留项目文件和个人数据。"
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES # Uninstalling page

!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

## The following two statements can be used to sign the installer and the uninstaller. The path to the binaries are provided in %1
#!uninstfinalize 'signtool --file "%1"'
#!finalize 'signtool --file "%1"'

Name "${INFO_PRODUCTNAME}"
OutFile "${INSTALLER_PATH}"
InstallDir "D:\${INFO_PRODUCTNAME}"
ShowInstDetails show # This will always show the installation details.

Function .onInit
   IfSilent 0 +3
   SetErrorLevel 1
   Quit
   !insertmacro wails.checkArchitecture
   ${GetDrives} "HDD" SelectDrive
   ReadRegStr $0 HKCU "${UNINST_KEY}" "DisplayIcon"
   StrCpy $1 $0 2
   ${If} $1 != "C:"
   ${AndIf} ${FileExists} "$0"
       ${GetParent} "$0" $INSTDIR
   ${EndIf}
FunctionEnd

Function SelectDrive
    StrCpy $0 $9 2
    StrCmp $0 "C:" skip
    StrCpy $INSTDIR "$0\${INFO_PRODUCTNAME}"
    Push "StopGetDrives"
    Return
    skip:
    Push ""
FunctionEnd

!include "webview2.nsh"

Function CheckEnvironment
    StrCpy $0 $INSTDIR 2
    StrCmp $0 "C:" invalidDrive
    StrCpy $1 "$0\"
    System::Call 'kernel32::GetDriveTypeW(w r1) i.r2'
    StrCmp $2 3 validDrive
    invalidDrive:
    MessageBox MB_OK "请在 C 盘以外的本地固定磁盘选择个人专用目录。数据库和缓存将保存在安装目录下。"
    Abort
    validDrive:
    Call RequireWebView
    StrCpy $2 "$INSTDIR"
    Call CheckWritable
    System::Call 'kernel32::GetDiskFreeSpaceExW(w r2, *l .r4, p 0, p 0) i.r5'
    ${If} $5 == 0
        MessageBox MB_OK "无法读取安装目录的剩余空间，请更换安装目录。"
        Abort
    ${EndIf}
    SectionGetSize 0 $5
    System::Int64Op $4 / 1024
    Pop $4
    System::Int64Op $4 < $5
    Pop $6
    ${If} $6 != 0
        MessageBox MB_OK "安装需要 $5 KB，当前仅有 $4 KB。请释放空间或更换目录。"
        Abort
    ${EndIf}
    StrCpy $2 "$INSTDIR\data"
    Call CheckWritable
    MessageBox MB_OK "Windows x64 检查通过。WebView2 版本 $WebViewVersion。$\r$\n安装需要 $5 KB，可用 $4 KB。$\r$\n数据和缓存目录：$INSTDIR\data$\r$\n首次启动将复制旧版数据库和加密配置，保留原件。"
FunctionEnd

Function CheckWritable
    ClearErrors
    CreateDirectory "$2"
    IfErrors failed
    GetTempFileName $3 "$2"
    IfErrors failed
    Delete "$3"
    Return
    failed:
    MessageBox MB_OK "无法写入 $2，请检查目录权限与磁盘剩余空间。"
    Abort
FunctionEnd

Section
    !insertmacro wails.setShellContext

    SetOutPath $INSTDIR
    File "/oname=Edict-agreement.txt" "agreement.txt"
    File "/oname=Edict-third-party.txt" "${NOTICE_PATH}"
    
    !insertmacro wails.files

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    !insertmacro wails.associateCustomProtocols
    
    !insertmacro wails.writeUninstaller
SectionEnd

Section "uninstall" 
    !insertmacro wails.setShellContext

    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Delete "$INSTDIR\Edict-agreement.txt"
    Delete "$INSTDIR\Edict-third-party.txt"

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    !insertmacro wails.deleteUninstaller
    RMDir "$INSTDIR"
SectionEnd
