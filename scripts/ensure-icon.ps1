# Ensure icon.ico exists for rsrc. Creates a minimal 32x32 blue icon if missing.
$iconPath = Join-Path $PSScriptRoot "..\cmd\GitMultiverse\icon.ico"
if (Test-Path $iconPath) { return }

Add-Type -AssemblyName System.Drawing
$size = 32
$bmp = New-Object System.Drawing.Bitmap($size, $size)
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.Clear([System.Drawing.Color]::FromArgb(0, 51, 153))
$g.Dispose()
$icon = [System.Drawing.Icon]::FromHandle($bmp.GetHicon())
$fs = [System.IO.File]::Create($iconPath)
$icon.Save($fs)
$fs.Close()
$bmp.Dispose()
Write-Host "Created icon.ico at $iconPath" -ForegroundColor Green
