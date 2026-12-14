@echo off
setlocal
set "ROOT=%~dp0"

where go >nul 2>nul
if errorlevel 1 (
  echo Go is not installed or not available in PATH.
  pause
  exit /b 1
)
where npm >nul 2>nul
if errorlevel 1 (
  echo Node.js and npm are not installed or not available in PATH.
  pause
  exit /b 1
)

if not exist "%ROOT%frontend\node_modules" (
  echo Installing frontend dependencies for the first run...
  pushd "%ROOT%frontend"
  call npm install
  if errorlevel 1 (
    popd
    echo Dependency installation failed.
    pause
    exit /b 1
  )
  popd
)

start "SisFlow API" cmd /k "cd /d ""%ROOT%"" && go run ./cmd/server"
start "SisFlow UI" cmd /k "cd /d ""%ROOT%frontend"" && npm run dev -- --host 127.0.0.1"

timeout /t 4 /nobreak >nul
start "" "http://127.0.0.1:5173/learning"
endlocal
