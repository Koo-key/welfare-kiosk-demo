@echo off
rem Download the on-device speech recognition model again
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0install-stt.ps1"
echo.
pause
