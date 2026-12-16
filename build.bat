@echo off
setlocal
cd /d "%~dp0"
where dotnet >nul 2>nul
if errorlevel 1 (
  echo .NET 8 SDK not found. Install it from https://dotnet.microsoft.com/download/dotnet/8.0
  pause
  exit /b 1
)
dotnet publish "stalzone server selector.csproj" -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o "dist"
if errorlevel 1 (
  echo Build failed.
  pause
  exit /b 1
)
copy /Y "cli.exe" "dist\cli.exe" >nul
copy /Y "service.exe" "dist\service.exe" >nul
if errorlevel 1 (
  echo Could not copy Tunnel Switcher helper binaries.
  pause
  exit /b 1
)
echo.
echo Build complete: dist\stalzone server selector.exe
echo Keep cli.exe and service.exe beside the main application.
pause
