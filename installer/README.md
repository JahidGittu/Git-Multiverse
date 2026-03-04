# GitMultiverse Windows Installer (WiX MSI)

Build a professional MSI installer for GitMultiverse using WiX Toolset v3.

## Prerequisites

**WiX Toolset v3.11+** (v3.14 recommended):

```powershell
# Option A: Chocolatey (easiest)
choco install wixtoolset

# Option B: Manual download
# https://wixtoolset.org/releases/  ->  WiX v3.14.1
# During setup, check "Add WiX to the system PATH"
```

**Go 1.22+** and the project binaries already built in `../bin/`.

## Build the Installer

**Option A: PowerShell (recommended, supports version)**
```powershell
.\installer\build-msi.ps1          # Uses 1.0.0 or from tag
.\installer\build-msi.ps1 1.2.3    # Specific version
```

**Option B: Batch**
```cmd
cd installer
build-msi.bat
```

This will:
1. Verify WiX Toolset is available
2. Check that all binaries exist in `../bin/`
3. Generate icon and banner images (via `scripts/gen_icon.go`)
4. Compile and link the MSI

Output: `GitMultiverse-1.0.0.msi`

## What Gets Installed

| Target | Content |
|--------|---------|
| `C:\Program Files\GitMultiverse\bin\gitm.exe` | CLI tool |
| `C:\Program Files\GitMultiverse\bin\git-interceptor.exe` | Git wrapper |
| `C:\Program Files\GitMultiverse\bin\gitmultiverse-server.exe` | Backend server |
| `C:\Program Files\GitMultiverse\bin\GitMultiverse.exe` | Desktop GUI |
| System PATH | `C:\Program Files\GitMultiverse\bin` added |
| Start Menu | GitMultiverse shortcut + Uninstall |

## Silent Install (Enterprise / IT)

```cmd
msiexec /i GitMultiverse-1.0.0.msi /qn
```

## Uninstall

```cmd
msiexec /x GitMultiverse-1.0.0.msi /qn
```

Or via **Settings > Apps > Installed Apps > GitMultiverse > Uninstall**.

## Files in This Folder

| File | Purpose |
|------|---------|
| `GitMultiverse.wxs` | WiX v3 MSI definition |
| `build-msi.bat` | Build script (calls candle + light) |
| `icon.ico` | Application icon |
| `Banner.bmp` | Installer top banner (493 x 58) |
| `Dialog.bmp` | Installer side dialog (493 x 312) |
| `License.rtf` | License displayed during install (RTF for WiX UI) |
| `License.txt` | Plain-text MIT license |

## Troubleshooting

**"WiX Toolset not found"** -- Install via `choco install wixtoolset` and open a new terminal.

**"Binaries not found"** -- Build the project first:

```powershell
.\scripts\build.ps1
# or
.\scripts\build-wails.ps1
```

**"Access denied during install"** -- Run the MSI as Administrator.
