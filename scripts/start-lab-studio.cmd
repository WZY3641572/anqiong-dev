@echo off
setlocal
set ROOT=%~dp0..
set LAB_STUDIO_BASE=http://127.0.0.1:18787
set LAB_STUDIO_AUTH_BASE=http://127.0.0.1:18787
set LAB_BIND=192.168.112.1
set LAB_DIRECT_HOST=192.168.112.1
set LAB_PLATFORM_HOST=192.168.112.1
echo Starting ANQIONG Lab Studio on http://127.0.0.1:8793
start "anqiong-lab-studio" /min "C:\tools\node\node.exe" "%ROOT%\lab-studio\server.mjs"
echo.
echo  Platform page: http://127.0.0.1:8788/#/labstudio
echo  Backend:       VM 2.3.0 via 18787
echo  Lab bind:      192.168.112.1 (VMnet8)
echo  Self-test:     node lab-studio\selftest.mjs
