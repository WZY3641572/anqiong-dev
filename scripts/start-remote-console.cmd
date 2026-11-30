@echo off
setlocal
set ROOT=%~dp0..
if not exist "%ROOT%\scratch" mkdir "%ROOT%\scratch"
echo Starting ANQIONG remote console on http://127.0.0.1:8791
start "anqiong-remote-console" /min "C:\tools\node\node.exe" "%ROOT%\remote-console\server.mjs"
echo.
echo  Platform: http://127.0.0.1:8788/#/remote
echo  Direct:   http://127.0.0.1:8791/
echo.
echo  Requires the UI proxy on 8788 for /remote/ routing.
