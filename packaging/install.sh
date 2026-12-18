#!/usr/bin/env sh
# One-line macOS & Linux installer for LlamaMesh
set -eu

REPO="r0bledas/LlamaMesh"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$ARCH" in
  x86_64|amd64)  PLATFORM_ARCH="amd64" ;;
  arm64|aarch64) PLATFORM_ARCH="arm64" ;;
  *) echo "Unsupported CPU architecture: $ARCH"; exit 1 ;;
esac

DEST_DIR="${HOME}/.local/bin"
mkdir -p "$DEST_DIR"

case "$OS" in
  darwin)
    ASSET="LlamaMesh-macos-${PLATFORM_ARCH}.zip"
    URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
    TMP_ZIP="$(mktemp -t llamamesh.XXXXXX).zip"
    echo "Downloading ${ASSET} from ${URL} ..."
    curl -fsSL "$URL" -o "$TMP_ZIP"

    APP_DIR="/Applications"
    if [ ! -w "$APP_DIR" ]; then
      APP_DIR="${HOME}/Applications"
      mkdir -p "$APP_DIR"
    fi
    rm -rf "${APP_DIR}/LlamaMesh.app"
    ditto -x -k "$TMP_ZIP" "$APP_DIR"
    rm -f "$TMP_ZIP"

    chmod 755 "${APP_DIR}/LlamaMesh.app/Contents/MacOS/llamamesh"
    xattr -dr com.apple.quarantine "${APP_DIR}/LlamaMesh.app" 2>/dev/null || true
    ln -sf "${APP_DIR}/LlamaMesh.app/Contents/MacOS/llamamesh" "${DEST_DIR}/llamamesh"

    echo "Installed App : ${APP_DIR}/LlamaMesh.app (double-click to open Web Studio)"
    echo "Installed CLI : ${DEST_DIR}/llamamesh"
    echo "Run 'open -a LlamaMesh' or '${DEST_DIR}/llamamesh' to get started."
    ;;
  linux)
    ASSET="llamamesh-linux-${PLATFORM_ARCH}"
    URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
    echo "Downloading ${ASSET} from ${URL} ..."
    curl -fsSL "$URL" -o "${DEST_DIR}/llamamesh"
    chmod +x "${DEST_DIR}/llamamesh"
    echo "Installed to ${DEST_DIR}/llamamesh"
    echo "Run '${DEST_DIR}/llamamesh' to start the Beginner Wizard or '${DEST_DIR}/llamamesh gui' to open Web Studio."
    ;;
  *)
    echo "Unsupported OS: $OS"
    exit 1
    ;;
esac
