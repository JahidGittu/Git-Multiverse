# GitMultiverse - Wails Build Script
# Builds the complete application with Wails (Go + WebView2)

$ErrorActionPreference = "Stop"

Write-Host "=== GitMultiverse Wails Build ===" -ForegroundColor Cyan
Write-Host ""

# Step 1: Generate installer assets (icon, banners)
Write-Host "[1/6] Generating installer assets..." -ForegroundColor Yellow
if (!(Test-Path "installer/icon.ico")) {
    Push-Location scripts
    go run gen_icon.go
    Pop-Location
    Write-Host "  Assets generated." -ForegroundColor Green
} else {
    Write-Host "  Assets already exist, skipping." -ForegroundColor Gray
}

# Step 2: Build CLI tools
Write-Host "[2/6] Building CLI (gitm.exe)..." -ForegroundColor Yellow
go build -o bin/gitm.exe ./cmd/cli
Write-Host "  gitm.exe built." -ForegroundColor Green

# Step 3: Build backend server
Write-Host "[3/6] Building backend server..." -ForegroundColor Yellow
go build -o bin/gitmultiverse-server.exe ./cmd/backend
Write-Host "  gitmultiverse-server.exe built." -ForegroundColor Green

# Step 4: Build git interceptor
Write-Host "[4/6] Building git interceptor..." -ForegroundColor Yellow
go build -o bin/git-interceptor.exe ./cmd/git-interceptor
Write-Host "  git-interceptor.exe built." -ForegroundColor Green

# Step 5: Copy binaries for embedding
Write-Host "[5/6] Preparing embedded binaries..." -ForegroundColor Yellow
$embedDir = "cmd/GitMultiverse/bin"
if (!(Test-Path $embedDir)) { New-Item -ItemType Directory -Path $embedDir -Force | Out-Null }
Copy-Item "bin/gitm.exe" "$embedDir/gitm.exe" -Force
Copy-Item "bin/gitmultiverse-server.exe" "$embedDir/gitmultiverse-server.exe" -Force
Copy-Item "bin/git-interceptor.exe" "$embedDir/git-interceptor.exe" -Force
Write-Host "  Binaries copied to embed directory." -ForegroundColor Green

# Step 6: Build Wails app
Write-Host "[6/6] Building Wails application..." -ForegroundColor Yellow

# Check if wails is available
$wailsPath = Get-Command wails -ErrorAction SilentlyContinue
if ($wailsPath) {
    wails build -platform windows/amd64
    Write-Host "  GitMultiverse.exe built with Wails." -ForegroundColor Green
} else {
    Write-Host "  Wails not found. Install with: go install github.com/wailsapp/wails/v2/cmd/wails@latest" -ForegroundColor Yellow
    Write-Host "  Building with standard Go build (lxn/walk fallback)..." -ForegroundColor Yellow

    # Install frontend dependencies and build
    Push-Location frontend
    if (!(Test-Path "node_modules")) {
        Write-Host "  Installing frontend dependencies..." -ForegroundColor Gray
        npm install
    }
    npm run build
    Pop-Location

    # Build Go binary with embedded frontend
    go build -ldflags "-H=windowsgui" -o bin/GitMultiverse.exe ./cmd/GitMultiverse
    Write-Host "  GitMultiverse.exe built (walk mode)." -ForegroundColor Green
}

Write-Host ""
Write-Host "=== Build Complete ===" -ForegroundColor Green
Write-Host ""
Write-Host "Output files:" -ForegroundColor Cyan
Write-Host "  bin/gitm.exe                    - CLI tool"
Write-Host "  bin/gitmultiverse-server.exe     - Backend server"
Write-Host "  bin/git-interceptor.exe          - Git wrapper"
Write-Host "  bin/GitMultiverse.exe            - Main application"
Write-Host ""
Write-Host "To create installer:" -ForegroundColor Cyan
Write-Host "  cd installer && .\build-msi.bat"
