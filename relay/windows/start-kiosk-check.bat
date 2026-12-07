@echo off
rem Shows every step of the kiosk start in this window (for troubleshooting)
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0start-kiosk.ps1"
echo.
pause
