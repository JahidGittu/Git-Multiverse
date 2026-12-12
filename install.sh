#!/bin/sh
set -e

# GitMultiverse installer for macOS and Linux (with SHA-256 verification)
# Usage: curl -fsSL https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.sh | sh

REPO="JahidGittu/Git-Multiverse"
TMPDIR=$(mktemp -d)
cleanup() { rm -rf "$TMPDIR"; }
trap cleanup EXIT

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

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    else
        echo ""
    fi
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
CHECKSUMS_URL="https://github.com/${REPO}/releases/download/${LATEST}/checksums.txt"

echo "Downloading GitMultiverse v${VERSION}..."
curl -fsSL "$URL" -o "${TMPDIR}/${ARCHIVE}"

echo "Verifying SHA-256 checksum..."
curl -fsSL "$CHECKSUMS_URL" -o "${TMPDIR}/checksums.txt"
EXPECTED=$(awk -v target="$ARCHIVE" '{ gsub(/^\.\//, "", $2); if ($2 == target) print tolower($1) }' "${TMPDIR}/checksums.txt" | head -1)
ACTUAL=$(sha256_file "${TMPDIR}/${ARCHIVE}" | tr '[:upper:]' '[:lower:]')

if [ -z "$EXPECTED" ] || [ -z "$ACTUAL" ] || [ "$EXPECTED" != "$ACTUAL" ]; then
    echo "Error: SHA-256 checksum verification failed (expected=${EXPECTED:-missing}, got=${ACTUAL:-missing})."
    exit 1
fi

echo "Extracting..."
tar -xzf "${TMPDIR}/${ARCHIVE}" -C "$TMPDIR"

# Run installer wizard only when an interactive terminal is available (or use --yes fallback)
if [ -f "${TMPDIR}/GitMultiverse" ]; then
    chmod +x "${TMPDIR}/GitMultiverse"
    echo ""
    if [ -t 0 ]; then
        echo "Starting GitMultiverse installer wizard..."
        "${TMPDIR}/GitMultiverse"
    else
        echo "Non-interactive shell detected; running unattended installer (--yes)..."
        "${TMPDIR}/GitMultiverse" --yes
    fi
else
    INSTALL_DIR="/usr/local/bin"
    echo "Installing to ${INSTALL_DIR} (may require sudo)..."
    if [ -w "$INSTALL_DIR" ]; then
        cp "${TMPDIR}/gitm" "${INSTALL_DIR}/gitm"
        chmod +x "${INSTALL_DIR}/gitm"
    else
        sudo cp "${TMPDIR}/gitm" "${INSTALL_DIR}/gitm"
        sudo chmod +x "${INSTALL_DIR}/gitm"
    fi
    echo ""
    echo "GitMultiverse CLI installed successfully!"
    echo "Run 'gitm --help' to get started."
fi
