; Action Tunnel installer for Windows (NSIS 3, built on Linux by build.sh:
;   makensis -DVERSION=0.6.3 -DAPPDIR=<source/windows/bin/app> -DOUTFILE=<...Setup.exe> ActionTunnel.nsi)
;
; Interactive: the usual wizard. Windows asks once for administrator rights.
; Silent (/S): what the Action Tunnel service runs for a remote update. It stops the
; service (which keeps everyone's sessions for the restart), replaces the files,
; installs and starts the service again, and the service brings the tray app back.

Unicode true
SetCompressor /SOLID lzma
RequestExecutionLevel admin
ManifestDPIAware true

!ifndef VERSION
  !define VERSION "0.0.0"
!endif
!define NAME "Action Tunnel"
!define REGKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\ActionTunnel"

Name "${NAME}"
OutFile "${OUTFILE}"
InstallDir "$PROGRAMFILES64\Action Tunnel"
InstallDirRegKey HKLM "${REGKEY}" "InstallLocation"
BrandingText "Action Tunnel ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Action Tunnel setup"
VIAddVersionKey "CompanyName" "Action Tunnel"
VIAddVersionKey "LegalCopyright" "Apache License 2.0"

!include "MUI2.nsh"
!include "x64.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "Set up Action Tunnel ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "Action Tunnel lets you wake, watch and control this PC, and move files between your devices, from your phone or any browser.$\r$\n$\r$\nIf you create a new cluster during setup, this PC will become the Cluster Master. You can change the Cluster Master after installation in Settings > Cluster > Cluster Masters.$\r$\n$\r$\nIt runs as a Windows service and shows a tray icon. If an older version is installed, it's updated in place and your settings are kept."
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open Action Tunnel now"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenApp

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "Action Tunnel needs 64-bit Windows 10 or 11." /SD IDOK
    Abort
  ${EndIf}
  SetRegView 64
FunctionEnd

; the tray app runs as the signed-in user, not as the administrator who installed:
; Explorer starts it in the user's own session
Function OpenApp
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\ActionTunnel.Desktop.exe"'
FunctionEnd

!macro WaitOrKill PROC
  ; wait up to ~10 s (20 x 500 ms) for ${PROC} to exit cleanly, then force-kill as a last resort
  StrLen $2 "${PROC}"
  StrCpy $5 "0"
  ${For} $R0 1 20
    nsExec::ExecToStack '"$SYSDIR\tasklist.exe" /fo csv /nh /fi "imagename eq ${PROC}"'
    Pop $0
    Pop $1
    ${If} $0 != 0
      StrCpy $5 "1"
      ${Break}
    ${EndIf}
    StrLen $3 $1
    IntOp $7 $3 - $2
    StrCpy $5 "0"
    IntOp $4 0 + 0
    ${While} $4 <= $7
      StrCpy $6 $1 $2 $4
      ${If} $6 == "${PROC}"
        StrCpy $5 "1"
        ${Break}
      ${EndIf}
      IntOp $4 $4 + 1
    ${EndWhile}
    ${If} $5 == "0"
      ${Break}
    ${EndIf}
    Sleep 500
  ${Next}
  ${If} $5 == "1"
    nsExec::Exec '"$SYSDIR\taskkill.exe" /im "${PROC}" /f'
    Pop $0
  ${EndIf}
!macroend

!macro StopAll
  DetailPrint "Stopping Action Tunnel…"
  ; "net stop" waits until the service has saved its state and stopped
  nsExec::Exec '"$SYSDIR\net.exe" stop ActionTunnel'
  Pop $0
  ; ask the tray app (running in a user session) for an orderly WebView2 shutdown instead of a hard kill
  ClearErrors
  FileOpen $0 "$INSTDIR\quit-for-update" w
  ${If} $0 != ""
    FileWrite $0 "update$\r$\n"
    FileClose $0
  ${EndIf}
  ClearErrors
  !insertmacro WaitOrKill "ActionTunnel.Desktop.exe"
  Delete "$INSTDIR\quit-for-update"
  !insertmacro WaitOrKill "ActionTunnel.Sensors.exe"
  Sleep 500
  ; still running (an older version that did not stop in time): end it
  nsExec::Exec '"$SYSDIR\taskkill.exe" /im ActionTunnel.exe /f'
  Pop $0
  Sleep 500
!macroend

Section "Action Tunnel" SecMain
  SectionIn RO
  SetShellVarContext all
  !insertmacro StopAll
  SetOutPath "$INSTDIR"
  SetOverwrite on
  File /r "${APPDIR}\*.*"
  ; files left by the in-place updates of 0.5 and earlier
  Delete "$INSTDIR\*.old"
  Delete "$INSTDIR\*.new"

  DetailPrint "Installing the Action Tunnel service…"
  nsExec::ExecToLog '"$INSTDIR\ActionTunnel.exe" -install'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONEXCLAMATION "The Action Tunnel service could not be installed (code $0). Run the setup again, or see the details above." /SD IDOK
  ${EndIf}

  CreateShortcut "$SMPROGRAMS\Action Tunnel.lnk" "$INSTDIR\ActionTunnel.Desktop.exe" "" "$INSTDIR\ActionTunnel.Desktop.exe"
  ; its taskbar ID, so the app's windows go under this entry and pins made from it
  ExecWait '"$INSTDIR\ActionTunnel.Desktop.exe" --stamp-links'
  WriteUninstaller "$INSTDIR\Uninstall Action Tunnel.exe"

  WriteRegStr HKLM "${REGKEY}" "DisplayName" "Action Tunnel"
  WriteRegStr HKLM "${REGKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${REGKEY}" "Publisher" "Action Tunnel"
  WriteRegStr HKLM "${REGKEY}" "DisplayIcon" "$INSTDIR\ActionTunnel.Desktop.exe"
  WriteRegStr HKLM "${REGKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${REGKEY}" "UninstallString" '"$INSTDIR\Uninstall Action Tunnel.exe"'
  WriteRegStr HKLM "${REGKEY}" "QuietUninstallString" '"$INSTDIR\Uninstall Action Tunnel.exe" /S'
  WriteRegDWORD HKLM "${REGKEY}" "NoModify" 1
  WriteRegDWORD HKLM "${REGKEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKLM "${REGKEY}" "EstimatedSize" $0
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  SetRegView 64
  !insertmacro StopAll
  nsExec::ExecToLog '"$INSTDIR\ActionTunnel.exe" -uninstall'
  Pop $0
  Sleep 500
  Delete "$SMPROGRAMS\Action Tunnel.lnk"
  ; remove the install folder only when it really is Action Tunnel's (never a drive root,
  ; Program Files, Windows, or a folder without ActionTunnel.exe)
  StrLen $0 "$INSTDIR"
  ${If} $0 > 3
  ${AndIf} "$INSTDIR" != "$PROGRAMFILES"
  ${AndIf} "$INSTDIR" != "$PROGRAMFILES64"
  ${AndIf} "$INSTDIR" != "$WINDIR"
  ${AndIf} "$INSTDIR" != "$SYSDIR"
  ${AndIf} ${FileExists} "$INSTDIR\ActionTunnel.exe"
    RMDir /r "$INSTDIR"
  ${EndIf}
  DeleteRegKey HKLM "${REGKEY}"
  ; settings stay in C:\ProgramData\ActionTunnel, so a reinstall keeps the site
  MessageBox MB_ICONINFORMATION "Action Tunnel was removed. Your settings stay in $APPDATA\ActionTunnel (ProgramData); delete that folder too for a clean removal." /SD IDOK
SectionEnd
