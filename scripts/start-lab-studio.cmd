@echo off
setlocal
set ROOT=%~dp0..
if not exist "%ROOT%\data" mkdir "%ROOT%\data"
if not exist "%ROOT%\data\supervisor.json" if exist "%ROOT%\data\supervisor.example.json" copy "%ROOT%\data\supervisor.example.json" "%ROOT%\data\supervisor.json" >nul
echo Starting ANQIONG Lab Studio on http://127.0.0.1:8793
start "anqiong-lab-studio" /min node "%ROOT%\lab-studio\server.mjs"
echo.
echo  Platform page: http://127.0.0.1:8788/#/labstudio
echo  Configure:     data\supervisor.json
