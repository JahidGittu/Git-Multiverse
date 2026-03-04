#!/bin/sh
set -e

# GitMultiverse CLI installer for macOS and Linux
# Usage: curl -fsSL https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.sh | sh

REPO="JahidGittu/Git-Multiverse"
INSTALL_DIR="/usr/local/bin"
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

echo "Installing GitMultiverse CLI v${VERSION}..."

ARCHIVE="gitmultiverse_${VERSION}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${LATEST}/${ARCHIVE}"

echo "Downloading ${URL}..."
curl -fsSL "$URL" -o "${TMPDIR}/${ARCHIVE}"

echo "Extracting..."
tar -xzf "${TMPDIR}/${ARCHIVE}" -C "$TMPDIR"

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
echo "Run 'gitm doctor' to verify your setup."
