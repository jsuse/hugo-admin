@echo off
rem hugo-admin 启动脚本（Windows）：读取同目录 .env 并启动服务
cd /d "%~dp0"
"%~dp0bin\hugo-admin.exe"