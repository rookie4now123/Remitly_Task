@echo off
if "%~1"=="" (
    echo Usage: run.bat ^<PORT^>
    exit /b 1
)

set APP_PORT=%1
echo Starting Stock Market on port %APP_PORT%...
docker-compose up --build -d