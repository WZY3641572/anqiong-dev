@echo off
setlocal
set ROOT=%~dp0..
cd /d "%ROOT%"
if not exist "%ROOT%\scratch" mkdir "%ROOT%\scratch"
start "anqiong-ui-2.2.0" /min "C:\tools\node\node.exe" "%ROOT%\scripts\anqiong-ui-proxy.js" 8788 8787
echo.
echo  ANQIONG UI 2.2.0  ^>  http://127.0.0.1:8788
echo  Backend 2.1.0      ^>  http://127.0.0.1:8787  (must already be running)
echo.
echo  This window only starts the local UI proxy. Close it to stop.
