@echo off
cd /d "%~dp0"
if exist "pc-remote-agent.exe" (
  pc-remote-agent.exe --lan=false --open-pair=true
) else (
  echo Brak pc-remote-agent.exe
  pause
)
