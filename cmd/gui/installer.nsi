Unicode true
RequestExecutionLevel admin
SetCompressor /SOLID lzma
SetCompressorDictSize 16

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "nsDialogs.nsh"

!define REGISTRATION_NAME "Sing Man"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${REGISTRATION_NAME}"
Var Updating
Var QuitFailed
Var AppBacked
Var ServiceBacked
Var AppMoved
Var ServiceMoved
Var PriorVersion

Name "Sing Man"
OutFile "${INSTALLER_OUTPUT}"
InstallDir "$PROGRAMFILES64\${REGISTRATION_NAME}"
!define MUI_ICON "assets\sing-man.ico"
!define MUI_UNICON "assets\sing-man.ico"
VIProductVersion "${NUMERIC_VERSION}.0"
VIAddVersionKey "ProductName" "Sing Man"
VIAddVersionKey "FileDescription" "Sing Man Installer"
VIAddVersionKey "FileVersion" "${PRODUCT_VERSION}"
VIAddVersionKey "ProductVersion" "${PRODUCT_VERSION}"
VIAddVersionKey "LegalCopyright" "Sing Man contributors"
ShowInstDetails show

!insertmacro MUI_PAGE_INSTFILES
UninstPage custom un.Confirm
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"

LangString WebViewFailed ${LANG_ENGLISH} "WebView2 could not be installed. Check your connection and try again."
LangString WebViewFailed ${LANG_SIMPCHINESE} "无法安装 WebView2。请检查网络连接后重试。"
LangString FailedUpdate ${LANG_ENGLISH} "Sing Man could not be installed. Close Sing Man and try again."
LangString FailedUpdate ${LANG_SIMPCHINESE} "无法安装 Sing Man。请退出 Sing Man 后重试。"
LangString CleanupDeferred ${LANG_ENGLISH} "Installation complete. Busy backup files will be removed on the next upgrade or uninstall."
LangString CleanupDeferred ${LANG_SIMPCHINESE} "安装已完成。被占用的备份文件将在下次升级或卸载时清理。"
LangString LaunchFailed ${LANG_ENGLISH} "Sing Man is installed but could not open. Retry now or open Sing Man from Start."
LangString LaunchFailed ${LANG_SIMPCHINESE} "Sing Man 已安装，但未能启动。请重试，或从开始菜单打开 Sing Man。"
LangString UninstallTitle ${LANG_ENGLISH} "Uninstall Sing Man"
LangString UninstallTitle ${LANG_SIMPCHINESE} "卸载 Sing Man"
LangString UninstallDetail ${LANG_ENGLISH} "Uninstalling removes the app, its settings, configurations and downloaded kernel."
LangString UninstallDetail ${LANG_SIMPCHINESE} "卸载会删除程序、设置、配置和已下载的内核。"
LangString UninstallFailed ${LANG_ENGLISH} "Could not complete the uninstall. Exit Sing Man and retry."
LangString UninstallFailed ${LANG_SIMPCHINESE} "无法完成卸载。请退出 Sing Man 后重试。"
LangString ProxyRestoreFailed ${LANG_ENGLISH} "The saved proxy settings are invalid. Check your Windows proxy settings after uninstalling."
LangString ProxyRestoreFailed ${LANG_SIMPCHINESE} "保存的代理设置已损坏。卸载后请检查 Windows 代理设置。"

Function .onInit
  System::Call 'kernel32::GetUserDefaultUILanguage() i .r0'
  IntOp $0 $0 & 0x3ff
  StrCmp $0 4 0 +2
  StrCpy $LANGUAGE ${LANG_SIMPCHINESE}
  SetRegView 64
  SetShellVarContext all
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/UPDATE" $1
  IfErrors standard_install
  ReadRegStr $1 HKLM "${UNINSTALL_KEY}" "InstallLocation"
  StrCmp $1 "$PROGRAMFILES64\${REGISTRATION_NAME}" 0 invalid_upgrade
  StrCmp $INSTDIR $1 0 invalid_upgrade
  StrCpy $Updating "1"
  Goto done
invalid_upgrade:
  MessageBox MB_OK|MB_ICONSTOP "$(FailedUpdate)" /SD IDOK
  SetErrorLevel 1
  Abort
standard_install:
  StrCpy $INSTDIR "$PROGRAMFILES64\${REGISTRATION_NAME}"
done:
FunctionEnd

Function un.onInit
  System::Call 'kernel32::GetUserDefaultUILanguage() i .r0'
  IntOp $0 $0 & 0x3ff
  StrCmp $0 4 0 +2
  StrCpy $LANGUAGE ${LANG_SIMPCHINESE}
  SetRegView 64
  SetShellVarContext all
  StrCmp $INSTDIR "$PROGRAMFILES64\${REGISTRATION_NAME}" done
  SetErrorLevel 1
  Abort
done:
FunctionEnd

Function EnsureWebView
retry:
  DetailPrint "WebView2"
  ClearErrors
  ExecWait '"$INSTDIR\sing-man-service.exe.new" --ensure-webview' $0
  IfErrors failed
  StrCmp $0 0 done
failed:
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(WebViewFailed)" /SD IDCANCEL IDRETRY retry
  SetErrors
  Return
done:
FunctionEnd

Section "Sing Man"
begin_install:
  StrCpy $QuitFailed ""
  StrCpy $AppBacked ""
  StrCpy $ServiceBacked ""
  StrCpy $AppMoved ""
  StrCpy $ServiceMoved ""
  CreateDirectory "$INSTDIR"
  System::Call 'kernel32::GetFileAttributesW(w "$INSTDIR") i .r0'
  IntOp $1 $0 & 0x410
  IntCmp $1 0x10 safe_install
  Goto report
safe_install:
  SetOutPath "$INSTDIR"
  Delete "$INSTDIR\Uninstall.exe.new"
  Delete "$INSTDIR\sing-man.exe.new"
  Delete "$INSTDIR\sing-man-service.exe.new"
  IfFileExists "$INSTDIR\Uninstall.exe.new" failed
  IfFileExists "$INSTDIR\sing-man.exe.new" failed
  IfFileExists "$INSTDIR\sing-man-service.exe.new" failed
  ClearErrors
  File /oname=sing-man.exe.new "${APP_BINARY}"
  File /oname=sing-man-service.exe.new "${SERVICE_BINARY}"
  IfErrors failed
  ClearErrors
  Call EnsureWebView
  IfErrors webview_failed
  ExecWait '"$INSTDIR\sing-man.exe.new" --verify-install' $0
  IfErrors failed
  StrCmp $0 0 0 failed
  IfFileExists "$INSTDIR\sing-man.exe" quit
  IfFileExists "$INSTDIR\sing-man.exe.old" 0 stop_service
  ClearErrors
  Rename "$INSTDIR\sing-man.exe.old" "$INSTDIR\sing-man.exe"
  IfErrors failed
quit:
  StrCpy $QuitFailed "1"
  ExecWait '"$INSTDIR\sing-man-service.exe.new" --desktop-quit' $0
  IfErrors failed
  StrCmp $0 0 0 failed
  StrCpy $QuitFailed ""
stop_service:
  ExecWait '"$INSTDIR\sing-man-service.exe.new" --stop' $0
  IfErrors failed
  StrCmp $0 0 0 failed
  IfFileExists "$INSTDIR\sing-man-service.exe" backup_app
  IfFileExists "$INSTDIR\sing-man-service.exe.old" 0 backup_app
  ClearErrors
  Rename "$INSTDIR\sing-man-service.exe.old" "$INSTDIR\sing-man-service.exe"
  IfErrors failed
backup_app:
  IfFileExists "$INSTDIR\sing-man.exe" 0 backup_service
  Delete "$INSTDIR\sing-man.exe.old"
  StrCpy $2 20
retry_backup:
  ClearErrors
  Rename "$INSTDIR\sing-man.exe" "$INSTDIR\sing-man.exe.old"
  IfErrors 0 app_backed
  IntOp $2 $2 - 1
  IntCmp $2 0 rollback rollback
  Sleep 200
  Goto retry_backup
app_backed:
  StrCpy $AppBacked "1"
backup_service:
  IfFileExists "$INSTDIR\sing-man-service.exe" 0 activate
  Delete "$INSTDIR\sing-man-service.exe.old"
  StrCpy $2 20
retry_service_backup:
  ClearErrors
  Rename "$INSTDIR\sing-man-service.exe" "$INSTDIR\sing-man-service.exe.old"
  IfErrors 0 service_backed
  IntOp $2 $2 - 1
  IntCmp $2 0 rollback rollback
  Sleep 200
  Goto retry_service_backup
service_backed:
  StrCpy $ServiceBacked "1"
activate:
  ClearErrors
  Rename "$INSTDIR\sing-man.exe.new" "$INSTDIR\sing-man.exe"
  IfErrors rollback
  StrCpy $AppMoved "1"
  Rename "$INSTDIR\sing-man-service.exe.new" "$INSTDIR\sing-man-service.exe"
  IfErrors rollback
  StrCpy $ServiceMoved "1"
  ExecWait '"$INSTDIR\sing-man-service.exe" --register' $0
  IfErrors rollback
  StrCmp $0 0 0 rollback
  ClearErrors
  ReadRegStr $PriorVersion HKLM "${UNINSTALL_KEY}" "DisplayVersion"
  ClearErrors
  WriteUninstaller "$INSTDIR\Uninstall.exe.new"
  IfErrors rollback
  ClearErrors
  CreateShortcut "$SMPROGRAMS\${REGISTRATION_NAME}.lnk" "$INSTDIR\sing-man.exe"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayName" "Sing Man"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\sing-man.exe"
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoRepair" 1
  IfErrors rollback
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayVersion" "${PRODUCT_VERSION}"
  IfErrors rollback
  System::Call 'kernel32::MoveFileExW(w "$INSTDIR\Uninstall.exe.new", w "$INSTDIR\Uninstall.exe", i 1) i .r0'
  StrCmp $0 0 0 committed
  StrCmp $PriorVersion "" rollback
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayVersion" "$PriorVersion"
  Goto rollback
committed:
!ifdef TEST_LOCK_BACKUPS
  ; CI only. Hold both old binaries until cleanup finishes, without racing Rename.
  FileOpen $8 "$INSTDIR\sing-man.exe.old" r
  FileOpen $9 "$INSTDIR\sing-man-service.exe.old" r
!endif
  StrCpy $2 20
cleanup_backups:
  Delete "$INSTDIR\sing-man.exe.old"
  Delete "$INSTDIR\sing-man-service.exe.old"
  IfFileExists "$INSTDIR\sing-man.exe.old" cleanup_busy
  IfFileExists "$INSTDIR\sing-man-service.exe.old" cleanup_busy cleanup_done
cleanup_busy:
  IntOp $2 $2 - 1
  IntCmp $2 0 cleanup_deferred cleanup_deferred
  Sleep 200
  Goto cleanup_backups
cleanup_deferred:
  DetailPrint "$(CleanupDeferred)"
  ClearErrors
cleanup_done:
!ifdef TEST_LOCK_BACKUPS
  FileClose $8
  FileClose $9
!endif
  StrCmp $Updating "1" launch
  IfSilent finished
launch:
  ClearErrors
  ExecWait '"$INSTDIR\sing-man-service.exe" --desktop-launch' $0
  IfErrors launch_failed
  StrCmp $0 0 0 launch_failed
  SetAutoClose true
  Goto finished
launch_failed:
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(LaunchFailed)" /SD IDCANCEL IDRETRY launch
  Goto finished
rollback:
  StrCmp $ServiceMoved "1" 0 undo_app
  StrCmp $ServiceBacked "1" undo_service
  StrCmp $AppBacked "1" unregister
  Delete "$SMPROGRAMS\${REGISTRATION_NAME}.lnk"
  DeleteRegKey HKLM "${UNINSTALL_KEY}"
unregister:
  ExecWait '"$INSTDIR\sing-man-service.exe" --unregister' $0
undo_service:
  Delete "$INSTDIR\sing-man-service.exe"
undo_app:
  StrCmp $AppMoved "1" 0 restore_files
  Delete "$INSTDIR\sing-man.exe"
restore_files:
  StrCmp $AppBacked "1" 0 +2
  Rename "$INSTDIR\sing-man.exe.old" "$INSTDIR\sing-man.exe"
  StrCmp $ServiceBacked "1" 0 failed
  Rename "$INSTDIR\sing-man-service.exe.old" "$INSTDIR\sing-man-service.exe"
  ExecWait '"$INSTDIR\sing-man-service.exe" --register' $0
  Goto failed
webview_failed:
  StrCmp $Updating "1" failed
  SetOutPath "$TEMP"
  Delete "$INSTDIR\Uninstall.exe.new"
  Delete "$INSTDIR\sing-man.exe.new"
  Delete "$INSTDIR\sing-man-service.exe.new"
  RMDir "$INSTDIR"
  Goto abort_install
failed:
  SetOutPath "$TEMP"
  Delete "$INSTDIR\Uninstall.exe.new"
  Delete "$INSTDIR\sing-man.exe.new"
  Delete "$INSTDIR\sing-man-service.exe.new"
  RMDir "$INSTDIR"
  StrCmp $QuitFailed "1" report
  StrCmp $Updating "1" 0 report
  IfFileExists "$INSTDIR\sing-man.exe" 0 report
  ClearErrors
  ExecWait '"$INSTDIR\sing-man-service.exe" --desktop-quit' $0
  IfErrors report
  StrCmp $0 0 0 report
  ExecWait '"$INSTDIR\sing-man-service.exe" --desktop-update-failed' $0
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
  nsDialogs::Show
FunctionEnd

Section "Uninstall"
  System::Call 'kernel32::GetFileAttributesW(w "$INSTDIR") i .r0'
  IntOp $1 $0 & 0x410
  IntCmp $1 0x10 safe_uninstall
  Goto failed
safe_uninstall:
  IfFileExists "$INSTDIR\sing-man-service.exe" app_check
  ClearErrors
  Rename "$INSTDIR\sing-man-service.exe.old" "$INSTDIR\sing-man-service.exe"
  IfErrors failed
app_check:
  IfFileExists "$INSTDIR\sing-man.exe" cleanup
  ClearErrors
  Rename "$INSTDIR\sing-man.exe.old" "$INSTDIR\sing-man.exe"
  IfErrors failed
cleanup:
  ExecWait '"$INSTDIR\sing-man-service.exe" --desktop-cleanup' $0
  IfErrors failed
  StrCmp $0 0 remove_service
  StrCmp $0 2 0 failed
  DetailPrint "$(ProxyRestoreFailed)"
  MessageBox MB_OK|MB_ICONEXCLAMATION "$(ProxyRestoreFailed)" /SD IDOK
remove_service:
  ExecWait '"$INSTDIR\sing-man-service.exe" --unregister' $0
  IfErrors failed
  StrCmp $0 0 0 failed
  StrCpy $2 20
remove_binary:
  Delete "$INSTDIR\sing-man.exe"
  Delete "$INSTDIR\sing-man-service.exe"
  IfFileExists "$INSTDIR\sing-man.exe" binary_busy
  IfFileExists "$INSTDIR\sing-man-service.exe" binary_busy remove_support
binary_busy:
  IntOp $2 $2 - 1
  IntCmp $2 0 failed failed
  Sleep 200
  Goto remove_binary
remove_support:
  Delete "$INSTDIR\sing-man.exe.old"
  Delete "$INSTDIR\Uninstall.exe.new"
  Delete "$INSTDIR\sing-man.exe.new"
  Delete "$INSTDIR\sing-man-service.exe.old"
  Delete "$INSTDIR\sing-man-service.exe.new"
  Delete "$SMPROGRAMS\${REGISTRATION_NAME}.lnk"
  Delete "$INSTDIR\Uninstall.exe"
  ClearErrors
  DeleteRegKey HKLM "${UNINSTALL_KEY}"
  IfErrors failed
  SetOutPath "$TEMP"
  ClearErrors
  RMDir "$INSTDIR"
  IfErrors failed
  Goto done
failed:
  MessageBox MB_OK|MB_ICONEXCLAMATION "$(UninstallFailed)" /SD IDOK
  SetErrorLevel 1
  Abort
done:
SectionEnd
