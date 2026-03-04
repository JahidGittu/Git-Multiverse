@echo off
setlocal EnableDelayedExpansion
REM GitMultiverse MSI Builder
REM This script builds the MSI installer using WiX Toolset

echo ==========================================
echo GitMultiverse MSI Builder
echo ==========================================
echo.

REM Find WiX: first check PATH, then default install locations
set "WIXBIN="
where candle >nul 2>&1
if %ERRORLEVEL% EQU 0 set "WIXBIN=yes"

if "%WIXBIN%"=="" (
    set "PF86=%ProgramFiles(x86)%"
    if exist "!PF86!\WiX Toolset v3.14\bin\candle.exe" (
        set "PATH=!PF86!\WiX Toolset v3.14\bin;%PATH%"
        set "WIXBIN=yes"
    )
)
if "%WIXBIN%"=="" (
    set "PF=%ProgramFiles%"
    if exist "!PF!\WiX Toolset v3.14\bin\candle.exe" (
        set "PATH=!PF!\WiX Toolset v3.14\bin;%PATH%"
        set "WIXBIN=yes"
    )
)
if "%WIXBIN%"=="" (
    echo ERROR: WiX Toolset not found!
    echo.
    echo Please do ONE of the following:
    echo 1. Install WiX v3.14.1 from https://wixtoolset.org/releases/
    echo    - During setup, check "Add WiX to the system PATH"
    echo 2. Or run: choco install wixtoolset
    echo.
    pause
    exit /b 1
)

echo WiX Toolset found!
echo.

REM Check if binaries exist
if not exist "..\bin\gitm.exe" (
    echo ERROR: gitm.exe not found in ..\bin\
    echo Please build the project first: .\scripts\build.ps1
    pause
    exit /b 1
)

if not exist "..\bin\git-interceptor.exe" (
    echo ERROR: git-interceptor.exe not found in ..\bin\
    echo Please build the project first: .\scripts\build.ps1
    pause
    exit /b 1
)

if not exist "..\bin\gitmultiverse-server.exe" (
    echo ERROR: gitmultiverse-server.exe not found in ..\bin\
    echo Please build the project first: .\scripts\build.ps1
    pause
    exit /b 1
)

if not exist "..\bin\GitMultiverse.exe" (
    echo ERROR: GitMultiverse.exe not found in ..\bin\
    echo Please build the project first: .\scripts\build.ps1
    pause
    exit /b 1
)

echo All binaries found!
echo.

REM Generate icon and banner images (Go script writes to installer/)
echo Generating installer icon and banner images...
go run ..\scripts\gen_icon.go
if %ERRORLEVEL% NEQ 0 (
    echo WARNING: Could not generate icon/banner. Ensure icon.ico, Banner.bmp, Dialog.bmp exist in installer\
)
call :createPlaceholderFiles

REM Clean previous builds
echo Cleaning previous builds...
if exist "*.wixobj" del /q "*.wixobj"
if exist "*.wixpdb" del /q "*.wixpdb"
if exist "GitMultiverse-1.0.0.msi" del /q "GitMultiverse-1.0.0.msi"

REM Compile (64-bit package for ProgramFiles64Folder)
echo.
echo Compiling WiX source...
candle.exe -nologo -arch x64 GitMultiverse.wxs -ext WixUIExtension -ext WixUtilExtension
if %ERRORLEVEL% NEQ 0 (
    echo ERROR: Compilation failed!
    if not "%GITHUB_ACTIONS%"=="true" pause
    exit /b 1
)

REM Link
echo.
echo Linking MSI...
light.exe -nologo GitMultiverse.wixobj -out GitMultiverse-1.0.0.msi -ext WixUIExtension -ext WixUtilExtension
if %ERRORLEVEL% NEQ 0 (
    echo ERROR: Linking failed!
    if not "%GITHUB_ACTIONS%"=="true" pause
    exit /b 1
)

echo.
echo ==========================================
echo SUCCESS! MSI Created!
echo ==========================================
echo.
echo File: GitMultiverse-1.0.0.msi
echo Location: %CD%\GitMultiverse-1.0.0.msi
echo.
echo To install, double-click the MSI file
echo or run: msiexec /i GitMultiverse-1.0.0.msi
echo.
if not "%GITHUB_ACTIONS%"=="true" pause
exit /b 0

:createPlaceholderFiles
REM License.rtf required by WixUI
if not exist "License.rtf" (
    echo Creating License.rtf...
    echo {\rtf1\ansi\deff0 {\fonttbl {\f0 Arial;}}\f0\fs20 MIT License - GitMultiverse} > License.rtf
)

exit /b 0
