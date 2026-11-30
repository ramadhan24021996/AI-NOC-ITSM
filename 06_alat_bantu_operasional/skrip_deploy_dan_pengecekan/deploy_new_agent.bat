@echo off
echo ===================================================
echo     OSI AI NOC - DEPLOYING NEW AGENT BINARIES
echo ===================================================
echo.
echo [+] Stopping Windows Service: OSI AI Agent...
net stop "OSI AI Agent"
echo.
echo [+] Killing running Tray Application...
taskkill /F /IM agent_tray.exe 2>nul
echo.
set REPO_ROOT=%~dp0..\..
echo [+] Copying new agent.exe to Program Files...
copy /Y "%REPO_ROOT%\02_program_siap_jalan_apps\paket_siap_sebar_dist\windows_agent.exe" "C:\Program Files\Company\PC Health Agent\agent.exe"
echo.
echo [+] Copying new agent_tray.exe to Program Files...
copy /Y "%REPO_ROOT%\02_program_siap_jalan_apps\paket_siap_sebar_dist\agent_tray.exe" "C:\Program Files\Company\PC Health Agent\agent_tray.exe"
echo.
echo [+] Starting Windows Service: OSI AI Agent...
net start "OSI AI Agent"
echo.
echo [+] Launching new Tray Application...
start "" "C:\Program Files\Company\PC Health Agent\agent_tray.exe"
echo.
echo [SUCCESS] Binary deployment complete!
pause
