@echo off
chcp 65001 >nul
cd /d "%~dp0"
taskkill /IM camview.exe /F >nul 2>&1
ping -n 3 127.0.0.1 >nul
start "" /B /WAIT camview.exe -reset -wait
start "" camview.exe -background
pause
