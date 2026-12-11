#!/bin/bash
set -e

# Cross-platform build script for GitMultiverse CLI
# Builds gitm, gitmultiverse-server, and git-interceptor for all platforms

VERSION="${1:-dev}"
OUTPUT_DIR="dist"

PLATFORMS=(
    "linux/amd64"
    "linux/arm64"
    "darwin/amd64"
    "darwin/arm64"
    "windows/amd64"
)

BINARIES=(
    "gitm:./cmd/cli"
    "gitmultiverse-server:./cmd/backend"
    "git-interceptor:./cmd/git-interceptor"
)

rm -rf "$OUTPUT_DIR"

for platform in "${PLATFORMS[@]}"; do
    IFS='/' read -r GOOS GOARCH <<< "$platform"
    platform_dir="${OUTPUT_DIR}/gitmultiverse_${VERSION}_${GOOS}_${GOARCH}"
    mkdir -p "$platform_dir"

    ext=""
    if [ "$GOOS" = "windows" ]; then ext=".exe"; fi

    echo "Building for ${GOOS}/${GOARCH}..."

    for entry in "${BINARIES[@]}"; do
        IFS=':' read -r name path <<< "$entry"
        CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH \
            go build -ldflags="-s -w -X github.com/gitmultiverse/gitmultiverse/internal/cmd.Version=${VERSION} -X main.version=${VERSION}" \
            -o "${platform_dir}/${name}${ext}" "$path"
    done

    if [ "$GOOS" = "windows" ]; then
        (cd "$OUTPUT_DIR" && zip -r "gitmultiverse_${VERSION}_${GOOS}_${GOARCH}.zip" "gitmultiverse_${VERSION}_${GOOS}_${GOARCH}")
    else
        (cd "$OUTPUT_DIR" && tar czf "gitmultiverse_${VERSION}_${GOOS}_${GOARCH}.tar.gz" "gitmultiverse_${VERSION}_${GOOS}_${GOARCH}")
    fi

    echo "  Done: ${platform_dir}"
done

echo ""
echo "All builds complete. Archives in ${OUTPUT_DIR}/"
ls -lh "${OUTPUT_DIR}"/*.{tar.gz,zip} 2>/dev/null
