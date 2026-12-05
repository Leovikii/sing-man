Unicode true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "nsDialogs.nsh"

!ifndef REGISTRATION_NAME
  !define REGISTRATION_NAME "Sing Man"
!endif
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${REGISTRATION_NAME}"
!define WEBVIEW_GUID "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
Var Updating
Var ClearDataCheckbox
Var RemoveData

Name "Sing Man"
OutFile "${INSTALLER_OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\${REGISTRATION_NAME}"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
!define MUI_ICON "assets\sing-man.ico"
!define MUI_UNICON "assets\sing-man.ico"
VIProductVersion "${NUMERIC_VERSION}.0"
VIAddVersionKey "ProductName" "Sing Man"
VIAddVersionKey "FileDescription" "Sing Man Installer"
VIAddVersionKey "FileVersion" "${PRODUCT_VERSION}"
VIAddVersionKey "ProductVersion" "${PRODUCT_VERSION}"
VIAddVersionKey "LegalCopyright" "Sing Man contributors"
ShowInstDetails show

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
UninstPage custom un.Confirm un.SaveOptions
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"

LangString WebViewFailed ${LANG_ENGLISH} "WebView2 could not be installed. Check your connection and try again."
LangString WebViewFailed ${LANG_SIMPCHINESE} "无法安装 WebView2。请检查网络连接后重试。"
LangString FailedUpdate ${LANG_ENGLISH} "Sing Man could not be installed. Close Sing Man and try again."
LangString FailedUpdate ${LANG_SIMPCHINESE} "无法安装 Sing Man。请退出 Sing Man 后重试。"
LangString LaunchFailed ${LANG_ENGLISH} "Sing Man is installed but could not open. Retry now or open Sing Man from Start."
LangString LaunchFailed ${LANG_SIMPCHINESE} "Sing Man 已安装，但未能启动。请重试，或从开始菜单打开 Sing Man。"
LangString ClearData ${LANG_ENGLISH} "Remove Sing Man settings, configurations, downloaded kernel and local data"
LangString ClearData ${LANG_SIMPCHINESE} "清理 Sing Man 的设置、配置、下载的内核和本地数据"
LangString UninstallTitle ${LANG_ENGLISH} "Uninstall Sing Man"
LangString UninstallTitle ${LANG_SIMPCHINESE} "卸载 Sing Man"
LangString UninstallDetail ${LANG_ENGLISH} "Review the options before uninstalling Sing Man."
LangString UninstallDetail ${LANG_SIMPCHINESE} "请在卸载 Sing Man 前确认清理选项。"
LangString CleanupFailed ${LANG_ENGLISH} "Could not remove $LOCALAPPDATA\${REGISTRATION_NAME}. Close any programs using it and retry."
LangString CleanupFailed ${LANG_SIMPCHINESE} "无法清理 $LOCALAPPDATA\${REGISTRATION_NAME}。请关闭正在使用该目录的程序后重试。"
LangString UninstallFailed ${LANG_ENGLISH} "Could not complete the uninstall. Exit Sing Man and retry."
LangString UninstallFailed ${LANG_SIMPCHINESE} "无法完成卸载。请退出 Sing Man 后重试。"

Function .onInit
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/UPDATE" $1
  IfErrors +2
  StrCpy $Updating "1"
  System::Call 'kernel32::GetUserDefaultUILanguage() i .r0'
  IntOp $0 $0 & 0x3ff
  StrCmp $0 4 0 +2
  StrCpy $LANGUAGE ${LANG_SIMPCHINESE}
FunctionEnd

Function ReadWebViewVersion
  SetRegView 32
  ReadRegStr $0 HKLM "Software\Microsoft\EdgeUpdate\Clients\${WEBVIEW_GUID}" "pv"
  StrCmp $0 "" machine64
  StrCmp $0 "0.0.0.0" 0 done
machine64:
  SetRegView 64
  ReadRegStr $0 HKLM "Software\Microsoft\EdgeUpdate\Clients\${WEBVIEW_GUID}" "pv"
  StrCmp $0 "" user
  StrCmp $0 "0.0.0.0" 0 done
user:
  ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\${WEBVIEW_GUID}" "pv"
done:
  SetRegView 64
  StrCmp $0 "0.0.0.0" 0 +2
  StrCpy $0 ""
FunctionEnd

Function EnsureWebView
  Call ReadWebViewVersion
  StrCmp $0 "" 0 done
  InitPluginsDir
  System::Call 'kernel32::SetEnvironmentVariableW(w "SING_MAN_WEBVIEW_INSTALLER", w "$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe") i.s'
  Pop $1
retry:
  DetailPrint "WebView2"
  nsExec::ExecToLog `"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "Invoke-WebRequest -UseBasicParsing -TimeoutSec 90 -Uri 'https://go.microsoft.com/fwlink/p/?LinkId=2124703' -OutFile $$env:SING_MAN_WEBVIEW_INSTALLER; if (-not $$?) { exit 1 }; $$sig = Get-AuthenticodeSignature -LiteralPath $$env:SING_MAN_WEBVIEW_INSTALLER; if ($$sig.Status -ne 'Valid' -or $$sig.SignerCertificate.Subject -notmatch '(^|, )O=Microsoft Corporation(,|$$)') { exit 1 }"`
  Pop $1
  StrCmp $1 0 0 failed
  ExecWait '"$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install' $1
  Call ReadWebViewVersion
  StrCmp $0 "" failed done
failed:
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(WebViewFailed)" /SD IDCANCEL IDRETRY retry
  SetErrorLevel 1
  Abort
done:
FunctionEnd

Section "Sing Man"
  SetRegView 64
  SetShellVarContext current
begin_install:
  Call EnsureWebView
  SetOutPath "$INSTDIR"
  IfFileExists "$INSTDIR\sing-man.exe" check_running
  IfFileExists "$INSTDIR\sing-man.exe.old" 0 stage
  ClearErrors
  Rename "$INSTDIR\sing-man.exe.old" "$INSTDIR\sing-man.exe"
  IfErrors failed
check_running:
  ClearErrors
  ExecWait '"$INSTDIR\sing-man.exe" --request-quit' $0
  IfErrors failed
  StrCmp $0 0 0 failed
stage:
  ClearErrors
  File /oname=sing-man.exe.new "${APP_BINARY}"
  IfErrors failed
  ExecWait '"$INSTDIR\sing-man.exe.new" --verify-install' $0
  IfErrors failed
  StrCmp $0 0 0 failed
  IfFileExists "$INSTDIR\sing-man.exe" 0 activate
  Delete "$INSTDIR\sing-man.exe.old"
  StrCpy $2 20
backup:
  ClearErrors
  Rename "$INSTDIR\sing-man.exe" "$INSTDIR\sing-man.exe.old"
  IfErrors 0 activate
  IntOp $2 $2 - 1
  IntCmp $2 0 failed failed
  Sleep 200
  Goto backup
activate:
  ClearErrors
  Rename "$INSTDIR\sing-man.exe.new" "$INSTDIR\sing-man.exe"
  IfErrors rollback
  ExecWait '"$INSTDIR\sing-man.exe" --verify-install' $0
  IfErrors rollback
  StrCmp $0 0 0 rollback
  ClearErrors
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  IfErrors rollback
  Delete "$INSTDIR\sing-man.exe.old"
  Delete "$INSTDIR\sing-man-update-failed"
  CreateShortcut "$SMPROGRAMS\${REGISTRATION_NAME}.lnk" "$INSTDIR\sing-man.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "Sing Man"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${PRODUCT_VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\sing-man.exe"
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  StrCmp $Updating "1" launch_update
  IfSilent finished
launch_interactive:
  ClearErrors
  Exec '"$INSTDIR\sing-man.exe"'
  IfErrors launch_failed
  SetAutoClose true
  Goto finished
launch_failed:
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(LaunchFailed)" IDRETRY launch_interactive
  Goto finished
launch_update:
  Exec '"$INSTDIR\sing-man.exe"'
  Goto finished
rollback:
  Delete "$INSTDIR\sing-man.exe"
  Rename "$INSTDIR\sing-man.exe.old" "$INSTDIR\sing-man.exe"
failed:
  Delete "$INSTDIR\sing-man.exe.new"
  StrCmp $Updating "1" 0 report
  IfFileExists "$INSTDIR\sing-man.exe" 0 report
  ClearErrors
  FileOpen $0 "$INSTDIR\sing-man-update-failed" w
  IfErrors +3
  FileWrite $0 "update failed"
  FileClose $0
  Exec '"$INSTDIR\sing-man.exe"'
report:
  StrCmp $Updating "1" report_update
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(FailedUpdate)" /SD IDCANCEL IDRETRY begin_install
  Goto abort_install
report_update:
  MessageBox MB_OK|MB_ICONSTOP "$(FailedUpdate)" /SD IDOK
abort_install:
  SetErrorLevel 1
  Abort
finished:
SectionEnd

Function un.Confirm
  !insertmacro MUI_HEADER_TEXT "$(UninstallTitle)" "$(UninstallDetail)"
  nsDialogs::Create 1018
  Pop $0
  StrCmp $0 error 0 +2
  Abort
  ${NSD_CreateLabel} 0 0 100% 22u "$INSTDIR"
  Pop $0
  ${NSD_CreateCheckbox} 0 30u 100% 28u "$(ClearData)"
  Pop $ClearDataCheckbox
  ${NSD_Check} $ClearDataCheckbox
  nsDialogs::Show
FunctionEnd

Function un.SaveOptions
  ${NSD_GetState} $ClearDataCheckbox $RemoveData
FunctionEnd

Section "Uninstall"
  SetRegView 64
  SetShellVarContext current
  IfFileExists "$INSTDIR\sing-man.exe" 0 cleanup
  ClearErrors
  ExecWait '"$INSTDIR\sing-man.exe" --prepare-uninstall' $0
  IfErrors failed
  StrCmp $0 0 0 failed
cleanup:
  StrCmp $RemoveData ${BST_CHECKED} 0 remove
  IfFileExists "$LOCALAPPDATA\${REGISTRATION_NAME}\" 0 remove
  ClearErrors
  RMDir /r "$LOCALAPPDATA\${REGISTRATION_NAME}"
  IfErrors 0 remove
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(CleanupFailed)" /SD IDCANCEL IDRETRY cleanup
  Goto failed
remove:
  StrCpy $2 20
remove_binary:
  Delete "$INSTDIR\sing-man.exe"
  IfFileExists "$INSTDIR\sing-man.exe" 0 remove_support
  IntOp $2 $2 - 1
  IntCmp $2 0 failed failed
  Sleep 200
  Goto remove_binary
remove_support:
  Delete "$INSTDIR\sing-man.exe.old"
  Delete "$INSTDIR\sing-man.exe.new"
  Delete "$INSTDIR\sing-man-update-failed"
  IfFileExists "$INSTDIR\sing-man.exe.old" failed
  IfFileExists "$INSTDIR\sing-man.exe.new" failed
  IfFileExists "$INSTDIR\sing-man-update-failed" failed
  Delete "$SMPROGRAMS\${REGISTRATION_NAME}.lnk"
  IfFileExists "$SMPROGRAMS\${REGISTRATION_NAME}.lnk" failed
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "${REGISTRATION_NAME}"
  Delete "$INSTDIR\Uninstall.exe"
  IfFileExists "$INSTDIR\Uninstall.exe" failed
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  RMDir "$INSTDIR"
  Goto done
failed:
  MessageBox MB_OK|MB_ICONEXCLAMATION "$(UninstallFailed)" /SD IDOK
  SetErrorLevel 1
  Abort
done:
SectionEnd
