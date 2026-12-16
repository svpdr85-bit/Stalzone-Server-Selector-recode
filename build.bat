@echo off
setlocal
cd /d "%~dp0"

where dotnet >nul 2>nul
if errorlevel 1 (
  echo .NET 8 SDK not found. Install it from https://dotnet.microsoft.com/download/dotnet/8.0
  pause
  exit /b 1
)
where go >nul 2>nul
if errorlevel 1 (
  echo Go 1.25 SDK not found. It is required to build the helper with individual-server exclusions.
  echo Install Go 1.25 or newer, then run build.bat again.
  pause
  exit /b 1
)
for /f %%G in ('powershell -NoProfile -ExecutionPolicy Bypass -Command "$v = (go env GOVERSION).Trim(); try { $parsed = [version]($v -replace '^go',''); if ($parsed -ge [version]'1.25') { exit 0 } else { exit 1 } } catch { exit 1 }"') do set GOVERSION=%%G
powershell -NoProfile -ExecutionPolicy Bypass -Command "$v = (go env GOVERSION).Trim(); try { $parsed = [version]($v -replace '^go',''); if ($parsed -lt [version]'1.25') { exit 1 } } catch { exit 1 }"
if errorlevel 1 (
  for /f %%G in ('go env GOVERSION') do set GOVERSION=%%G
  echo Go 1.25 or newer is required. Detected: %GOVERSION%
  echo Install Go 1.25 or newer, then reopen the terminal.
  pause
  exit /b 1
)

if exist "dist" rmdir /s /q "dist"
mkdir "dist"

echo [1/2] Building WPF application...
dotnet publish "stalzone server selector.csproj" -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o "dist"
if errorlevel 1 goto :failed

echo [2/2] Building updated Windows tunnel helper...
pushd "helper-src"
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -trimpath -ldflags="-s -w" -o "..\dist\cli.exe" ./cmd/cli
if errorlevel 1 (popd & goto :failed)
go build -trimpath -ldflags="-s -w -H=windowsgui" -o "..\dist\service.exe" ./cmd/service
if errorlevel 1 (popd & goto :failed)
popd

echo.
echo Build complete: dist\stalzone server selector.exe
echo The updated cli.exe and service.exe are included in dist.
echo Keep all three files together.
pause
exit /b 0

:failed
echo.
echo Build failed. Check the error messages above.
pause
exit /b 1
