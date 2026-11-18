; Inno Setup script for a signed, single-file Action Tunnel installer.
; Build on Windows with Inno Setup 6: iscc ActionTunnel.iss
; Expects the compiled files in ..\..\..\windows\app (as produced by build.sh).
#define AppVersion "0.3.2"

[Setup]
AppId={{D1ACDAE0-5765-455B-8D09-0BD16D23483D}
AppName=Action Tunnel
AppVersion={#AppVersion}
AppPublisher=Action Tunnel
DefaultDirName={autopf}\Action Tunnel
DefaultGroupName=Action Tunnel
OutputBaseFilename=ActionTunnel-{#AppVersion}-Setup
SetupIconFile=..\..\assets\icon.ico
UninstallDisplayIcon={app}\ActionTunnel.Desktop.exe
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=admin
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
; SignTool=signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 /a $f

[Files]
Source: "..\..\..\windows\app\*"; DestDir: "{app}"; Flags: recursesubdirs ignoreversion

[Icons]
Name: "{group}\Action Tunnel"; Filename: "{app}\ActionTunnel.Desktop.exe"
Name: "{group}\Uninstall Action Tunnel"; Filename: "{uninstallexe}"

[Run]
Filename: "{app}\ActionTunnel.exe"; Parameters: "-install"; StatusMsg: "Installing the Action Tunnel service..."; Flags: runhidden waituntilterminated
Filename: "{app}\ActionTunnel.Desktop.exe"; Description: "Open Action Tunnel"; Flags: postinstall nowait skipifsilent

[UninstallRun]
Filename: "{cmd}"; Parameters: "/c taskkill /im ActionTunnel.Desktop.exe /f"; Flags: runhidden; RunOnceId: "KillTray"
Filename: "{app}\ActionTunnel.exe"; Parameters: "-uninstall"; Flags: runhidden waituntilterminated; RunOnceId: "RemoveService"

[Code]
procedure CurStepChanged(CurStep: TSetupStep);
var R: Integer;
begin
  if CurStep = ssInstall then begin
    Exec(ExpandConstant('{sys}\sc.exe'), 'stop ActionTunnel', '', SW_HIDE, ewWaitUntilTerminated, R);
    Exec(ExpandConstant('{sys}\taskkill.exe'), '/im ActionTunnel.Desktop.exe /f', '', SW_HIDE, ewWaitUntilTerminated, R);
    Exec(ExpandConstant('{sys}\taskkill.exe'), '/im ActionTunnel.Sensors.exe /f', '', SW_HIDE, ewWaitUntilTerminated, R);
    Sleep(2000);
  end;
end;
