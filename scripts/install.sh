#!/usr/bin/env sh
set -eu

REPO="eraygdev/reta-toolkit"
INSTALL_DIR="${HOME}/.local/bin"
BIN_PATH="${INSTALL_DIR}/reta"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
    linux|darwin) ;;
    *)
        echo "Unsupported OS: $OS" >&2
        exit 1
        ;;
esac

case "$ARCH" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *)
        echo "Unsupported architecture: $ARCH" >&2
        exit 1
        ;;
esac

ASSET="reta-${OS}-${ARCH}"
URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
CHECKSUM_URL="https://github.com/${REPO}/releases/latest/download/checksums.txt"

TMP_DIR="$(mktemp -d)"
cleanup_tmp() {
    rm -rf "$TMP_DIR"
}
trap cleanup_tmp EXIT

TMP_BIN="${TMP_DIR}/${ASSET}"
TMP_SUMS="${TMP_DIR}/checksums.txt"

mkdir -p "$INSTALL_DIR"
echo "Downloading ${ASSET}..."
if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$URL" -o "$TMP_BIN"
    curl -fsSL "$CHECKSUM_URL" -o "$TMP_SUMS"
elif command -v wget >/dev/null 2>&1; then
    wget -qO "$TMP_BIN" "$URL"
    wget -qO "$TMP_SUMS" "$CHECKSUM_URL"
else
    echo "Error: curl or wget is required." >&2
    exit 1
fi

EXPECTED_HASH="$(awk -v asset="$ASSET" '{ f=$2; sub(/^\*/, "", f); if (f == asset) { print tolower($1); exit } }' "$TMP_SUMS")"
if [ -z "$EXPECTED_HASH" ]; then
    echo "Error: checksum entry not found for ${ASSET}." >&2
    exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL_HASH="$(sha256sum "$TMP_BIN" | awk '{print tolower($1)}')"
elif command -v shasum >/dev/null 2>&1; then
    ACTUAL_HASH="$(shasum -a 256 "$TMP_BIN" | awk '{print tolower($1)}')"
else
    echo "Error: sha256sum or shasum is required to verify download." >&2
    exit 1
fi
if [ "$ACTUAL_HASH" != "$EXPECTED_HASH" ]; then
    echo "Error: checksum mismatch for ${ASSET}." >&2
    exit 1
fi

mv "$TMP_BIN" "$BIN_PATH"
chmod +x "$BIN_PATH"

if [ "$OS" = "darwin" ] && command -v xattr >/dev/null 2>&1; then
    xattr -d com.apple.quarantine "$BIN_PATH" 2>/dev/null || true
fi

if ! "$BIN_PATH" --version >/dev/null 2>&1 \
    || ! "$BIN_PATH" port --help >/dev/null 2>&1 \
    || ! "$BIN_PATH" clean --help >/dev/null 2>&1 \
    || ! RETA_INTERNAL=1 "$BIN_PATH" export --help >/dev/null 2>&1; then
    echo "Error: installed binary failed integration checks (port, clean, export)." >&2
    exit 1
fi

"$BIN_PATH" doctor --fix >/dev/null 2>&1 || true
if [ ! -f "$HOME/.reta/lib/base.mk" ]; then
    echo "Warning: ~/.reta/lib/base.mk was not created; run 'reta doctor --fix'." >&2
fi

BLOCK_START="# ===RETA*==="
BLOCK_END="# ==========="
for rc in "$HOME/.bashrc" "$HOME/.zshrc"; do
    [ -f "$rc" ] || continue
    if ! grep -Fqsx "$BLOCK_START" "$rc" 2>/dev/null; then
        printf '\n%s\ncommand -v reta >/dev/null 2>&1 && eval "$(reta shell-init)"\n%s\n' "$BLOCK_START" "$BLOCK_END" >> "$rc"
        echo "Added rcd integration to $rc"
    fi
done

echo "Installed reta to $BIN_PATH"
case ":$PATH:" in
    *":$INSTALL_DIR:"*) ;;
    *) echo "Add to PATH: export PATH=\"\$HOME/.local/bin:\$PATH\"" ;;
esac