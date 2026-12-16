@echo off
setlocal DisableDelayedExpansion

cd /d "%~dp0\.." || exit /b 1

set "REF_NAME="
set "RESOURCE_VERSION=0.0.0"
set "COMMIT=unknown"
for /f "eol=: delims=" %%i in ('git describe --tags --exact-match HEAD 2^>nul') do set "REF_NAME=%%i"
if defined REF_NAME (
    rem Windows versions contain up to four unsigned 16-bit components.
    for /f %%i in ('powershell.exe -NoProfile -Command "$v = ($env:REF_NAME -creplace '^v','') -as [version]; if ($v -and -not (@($v.Major,$v.Minor,$v.Build,$v.Revision) -gt 65535)) { $v.ToString() }"') do set "RESOURCE_VERSION=%%i"
) else (
    for /f "eol=: delims=" %%i in ('git branch --show-current 2^>nul') do set "REF_NAME=%%i"
)
if not defined REF_NAME set "REF_NAME=dev"
for /f %%i in ('git rev-parse --short^=7 HEAD 2^>nul') do set "COMMIT=%%i"

go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 --out rsrc --file-version "%RESOURCE_VERSION%" --product-version "%RESOURCE_VERSION%" || exit /b 1
copy /y /b rsrc_windows_amd64.syso cmd\cli\ || exit /b 1
copy /y /b rsrc_windows_amd64.syso cmd\service\ || exit /b 1

setlocal EnableDelayedExpansion
set "INFO=github.com/SilentBless/stalzone-tunnel-switcher/internal/buildinfo"
set "LDFLAGS=-s -w -X !INFO!.Version=!REF_NAME! -X !INFO!.Commit=!COMMIT!"
go build -trimpath -ldflags="!LDFLAGS!" -o cli.exe .\cmd\cli || exit /b 1
go build -trimpath -ldflags="!LDFLAGS! -H=windowsgui" -o service.exe .\cmd\service || exit /b 1
exit /b 0
