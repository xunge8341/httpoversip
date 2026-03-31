@echo off
setlocal
if not exist "%~dp0httpoversip.exe" (
  echo httpoversip.exe not found in current directory
  exit /b 1
)
"%~dp0httpoversip.exe"
