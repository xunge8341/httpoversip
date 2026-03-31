@echo off
setlocal
powershell -ExecutionPolicy Bypass -File "%~dp0validate_gateway_ladder.ps1" %*
