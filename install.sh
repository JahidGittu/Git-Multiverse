#!/bin/sh
set -e

# GitMultiverse installer for macOS and Linux (same wizard as Windows .exe)
# Usage: curl -fsSL https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.sh | sh

REPO="JahidGittu/Git-Multiverse"
TMPDIR=$(mktemp -d)

get_os() {
    case "$(uname -s)" in
        Linux*)  echo "linux" ;;
        Darwin*) echo "darwin" ;;
        *)       echo "unsupported"; exit 1 ;;
    esac
}

get_arch() {
    case "$(uname -m)" in
        x86_64|amd64)  echo "amd64" ;;
        arm64|aarch64) echo "arm64" ;;
        *)             echo "unsupported"; exit 1 ;;
    esac
}

OS=$(get_os)
ARCH=$(get_arch)

echo "Detecting system: ${OS}/${ARCH}"

LATEST=$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | head -1 | cut -d'"' -f4)
VERSION="${LATEST#v}"

if [ -z "$VERSION" ]; then
    echo "Error: Could not determine latest version"
    exit 1
fi

ARCHIVE="GitMultiverse-$(if [ "$OS" = "darwin" ]; then echo "macOS"; else echo "Linux"; fi)-${ARCH}-${VERSION}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${LATEST}/${ARCHIVE}"

echo "Downloading GitMultiverse v${VERSION}..."
curl -fsSL "$URL" -o "${TMPDIR}/${ARCHIVE}"

echo "Extracting..."
tar -xzf "${TMPDIR}/${ARCHIVE}" -C "$TMPDIR"

# Run the installer wizard (same 5 steps as Windows .exe)
if [ -f "${TMPDIR}/GitMultiverse" ]; then
    chmod +x "${TMPDIR}/GitMultiverse"
    echo ""
    echo "Starting GitMultiverse installer wizard..."
    echo ""
    exec "${TMPDIR}/GitMultiverse"
else
    # Fallback: manual install if installer not in archive
    INSTALL_DIR="/usr/local/bin"
    echo "Installing to ${INSTALL_DIR} (may require sudo)..."
    if [ -w "$INSTALL_DIR" ]; then
        cp "${TMPDIR}/gitm" "${INSTALL_DIR}/gitm"
        chmod +x "${INSTALL_DIR}/gitm"
    else
        sudo cp "${TMPDIR}/gitm" "${INSTALL_DIR}/gitm"
        sudo chmod +x "${INSTALL_DIR}/gitm"
    fi
    rm -rf "$TMPDIR"
    echo ""
    echo "GitMultiverse CLI installed successfully!"
    echo "Run 'gitm --help' to get started."
fi
