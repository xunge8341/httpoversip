@echo off
setlocal
powershell -ExecutionPolicy Bypass -File "%~dp0start_synthetic_origin.ps1" %*
