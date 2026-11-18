@echo off
setlocal
net session >nul 2>&1
if errorlevel 1 (
  powershell -NoProfile -Command "Start-Process -Verb RunAs -FilePath '%~f0'"
  exit /b
)
set "DEST=%ProgramFiles%\Action Tunnel"
taskkill /im ActionTunnel.Desktop.exe /f >nul 2>&1
"%DEST%\ActionTunnel.exe" -uninstall
taskkill /im ActionTunnel.Sensors.exe /f >nul 2>&1
del "%ProgramData%\Microsoft\Windows\Start Menu\Programs\Action Tunnel.lnk" >nul 2>&1
rmdir /s /q "%DEST%"
echo.
echo Action Tunnel was removed. Your settings stay in %ProgramData%\ActionTunnel
echo (delete that folder too for a clean removal).
pause
