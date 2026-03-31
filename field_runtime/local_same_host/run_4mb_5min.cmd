@echo off
setlocal
powershell -ExecutionPolicy Bypass -File "%~dp0run_4mb_5min.ps1" %*
