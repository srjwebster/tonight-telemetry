!include "MUI2.nsh"

!ifndef APP_VERSION
  !define APP_VERSION "0.1.0"
!endif

!define APP_NAME "Tonight in the Verse Telemetry"
!define EXE_NAME "tonight-telemetry.exe"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\TonightInTheVerseTelemetry"

Name "${APP_NAME} ${APP_VERSION}"
OutFile "../dist/tonight-telemetry-setup.exe"
InstallDir "$LOCALAPPDATA\Tonight in the Verse\Telemetry"
InstallDirRegKey HKCU "Software\TonightInTheVerse\Telemetry" "InstallDir"
RequestExecutionLevel user
ShowInstDetails show
ShowUninstDetails show

!define MUI_ABORTWARNING
!define MUI_ICON "../internal/ui/icon.ico"
!define MUI_UNICON "../internal/ui/icon.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXE_NAME}"
!define MUI_FINISHPAGE_RUN_TEXT "Start ${APP_NAME} now"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "Telemetry Helper (required)" SecMain
  SectionIn RO
  SetOutPath "$INSTDIR"
  File "../dist/${EXE_NAME}"
  File "../internal/ui/icon.ico"
  File "README.txt"

  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKCU "Software\TonightInTheVerse\Telemetry" "InstallDir" "$INSTDIR"

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "Tonight in the Verse"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\icon.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1

  CreateDirectory "$SMPROGRAMS\Tonight in the Verse"
  CreateShortCut "$SMPROGRAMS\Tonight in the Verse\${APP_NAME}.lnk" "$INSTDIR\${EXE_NAME}" "" "$INSTDIR\icon.ico" 0
  CreateShortCut "$SMPROGRAMS\Tonight in the Verse\Uninstall Telemetry Helper.lnk" "$INSTDIR\Uninstall.exe" "" "$INSTDIR\icon.ico" 0
SectionEnd

Section "Start with Windows" SecStartup
  CreateShortCut "$SMSTARTUP\${APP_NAME}.lnk" "$INSTDIR\${EXE_NAME}" "--minimized" "$INSTDIR\icon.ico" 0
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} "Installs the read-only Star Citizen local telemetry bridge."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecStartup} "Launches the helper in the background when you sign in to Windows."
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  Delete "$SMSTARTUP\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\Tonight in the Verse\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\Tonight in the Verse\Uninstall Telemetry Helper.lnk"
  RMDir "$SMPROGRAMS\Tonight in the Verse"

  Delete "$INSTDIR\${EXE_NAME}"
  Delete "$INSTDIR\icon.ico"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  RMDir "$LOCALAPPDATA\Tonight in the Verse"

  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  DeleteRegKey HKCU "Software\TonightInTheVerse\Telemetry"
SectionEnd
