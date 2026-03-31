@echo off
setlocal
powershell -ExecutionPolicy Bypass -File "%~dp0start_local_capacity_stack.ps1" %*
