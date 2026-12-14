#!/usr/bin/env sh
# One-line macOS & Linux installer for LlamaMesh
set -eu

REPO="r0bledas/LlamaMesh"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
  darwin) PLATFORM_OS="macos" ;;
  linux)  PLATFORM_OS="linux" ;;
  *) echo "Unsupported OS: $OS"; exit 1 ;;
esac

case "$ARCH" in
  x86_64|amd64)  PLATFORM_ARCH="amd64" ;;
  arm64|aarch64) PLATFORM_ARCH="arm64" ;;
  *) echo "Unsupported CPU architecture: $ARCH"; exit 1 ;;
esac

ASSET="llamamesh-${PLATFORM_OS}-${PLATFORM_ARCH}"
DEST_DIR="${HOME}/.local/bin"
mkdir -p "$DEST_DIR"

URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
echo "Downloading ${ASSET} from ${URL} ..."
curl -fsSL "$URL" -o "${DEST_DIR}/llamamesh"
chmod +x "${DEST_DIR}/llamamesh"

echo "Installed to ${DEST_DIR}/llamamesh"
echo "Run '${DEST_DIR}/llamamesh' to start the Beginner Wizard or '${DEST_DIR}/llamamesh gui' to open Web Studio."
