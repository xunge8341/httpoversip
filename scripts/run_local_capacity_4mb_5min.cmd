@echo off
setlocal
powershell -ExecutionPolicy Bypass -File "%~dp0run_local_capacity_4mb_5min.ps1" %*
