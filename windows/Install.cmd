@echo off
rem Action Tunnel installer. Asks for administrator rights once, installs the
rem service (starts with Windows, runs as LocalSystem), the tray app for every
rem user, and the firewall rules, then opens Action Tunnel.
setlocal
net session >nul 2>&1
if errorlevel 1 (
  powershell -NoProfile -Command "Start-Process -Verb RunAs -FilePath '%~f0'"
  exit /b
)
set "DEST=%ProgramFiles%\Action Tunnel"
echo Installing Action Tunnel into "%DEST%" ...
sc query ActionTunnel >nul 2>&1 && (
  sc stop ActionTunnel >nul 2>&1
  timeout /t 3 /nobreak >nul
)
taskkill /im ActionTunnel.Desktop.exe /f >nul 2>&1
taskkill /im ActionTunnel.Sensors.exe /f >nul 2>&1
robocopy "%~dp0app" "%DEST%" /E /NFL /NDL /NJH /NJS /NP >nul
if errorlevel 8 (
  echo Copying failed.
  pause
  exit /b 1
)
"%DEST%\ActionTunnel.exe" -install
if errorlevel 1 (
  echo.
  echo The service could not be installed. See the message above.
  pause
  exit /b 1
)
powershell -NoProfile -Command "$s=(New-Object -ComObject WScript.Shell).CreateShortcut([Environment]::GetFolderPath('CommonPrograms')+'\Action Tunnel.lnk');$s.TargetPath='%DEST%\ActionTunnel.Desktop.exe';$s.IconLocation='%DEST%\ActionTunnel.Desktop.exe';$s.Save()"
echo.
echo Action Tunnel is installed. It opens now; the setup code is shown there and in the tray icon.
start "" "%DEST%\ActionTunnel.Desktop.exe"
timeout /t 5 >nul
