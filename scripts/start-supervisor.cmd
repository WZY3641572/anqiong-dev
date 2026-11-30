@echo off
setlocal
set ROOT=%~dp0..
echo Starting ANQIONG supervisor on http://127.0.0.1:8792
start "anqiong-supervisor" /min "C:\tools\node\node.exe" "%ROOT%\supervisor\server.mjs"
echo.
echo  Platform page: http://127.0.0.1:8788/#/supervisor
echo  Config:        %ROOT%\data\supervisor.json
