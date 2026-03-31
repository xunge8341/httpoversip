@echo off
setlocal
powershell -ExecutionPolicy Bypass -File "%~dp0start_gateway_upstream.ps1" %*
