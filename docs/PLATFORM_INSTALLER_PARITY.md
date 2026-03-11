# Platform Installer & Uninstaller Parity

## Parity Achieved ✅

All platforms now have the **same 5-step installer wizard** and **same uninstaller wizard**.

| Platform | Installer Wizard | Uninstaller Wizard | Same Flow |
|----------|------------------|--------------------|-----------|
| **Windows** | ✅ Yes (GUI) | ✅ Yes (GUI) | ✅ |
| **macOS** | ✅ Yes (TUI) | ✅ Yes (TUI) | ✅ |
| **Linux** | ✅ Yes (TUI) | ✅ Yes (TUI) | ✅ |

## Windows

- **Installer:** `GitMultiverse-Windows-X.X.X.exe` (GUI)
- **Uninstaller:** Control Panel (Settings > Apps) or `GitMultiverse.exe --uninstall`
- **Technology:** lxn/walk

## macOS & Linux

- **Installer:** Run `GitMultiverse` from the release tarball, or `install.sh` (runs wizard)
- **Uninstaller:** `GitMultiverse --uninstall` (from PATH after install)
- **Technology:** TUI (survey) — same 5 steps as Windows
