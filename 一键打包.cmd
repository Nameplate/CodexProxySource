@echo off
setlocal DisableDelayedExpansion
pushd "%~dp0" || exit /b 1
set "PYTHONUTF8=1"
"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoLogo -NoProfile -File ".\build.ps1" -Target all
if errorlevel 1 (
    echo.
    echo Build failed. See the error above.
    if /i not "%~1"=="--no-open" pause
    popd
    exit /b 1
)
if /i not "%~1"=="--no-open" start "" "%~dp0dist"
popd
exit /b 0
