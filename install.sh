#!/usr/bin/env sh
set -eu

BASE_URL="${EVDL_DOWNLOAD_BASE:-https://easy.921217.xyz/downloads/easy_vdl/cli}"
INSTALL_DIR="${EVDL_INSTALL_DIR:-$HOME/.local/bin}"

OS_RAW="$(uname -s)"
ARCH_RAW="$(uname -m)"

case "$OS_RAW" in
  Darwin) OS="darwin" ;;
  Linux)  OS="linux" ;;
  *)
    echo "Unsupported OS: $OS_RAW" >&2
    exit 1
    ;;
esac

case "$ARCH_RAW" in
  arm64|aarch64) ARCH="arm64" ;;
  x86_64|amd64)  ARCH="amd64" ;;
  *)
    echo "Unsupported architecture: $ARCH_RAW" >&2
    exit 1
    ;;
esac

BIN_NAME="evdl-${OS}-${ARCH}"
BIN_URL="${BASE_URL}/${BIN_NAME}"
SUMS_URL="${BASE_URL}/SHA256SUMS.txt"

mkdir -p "$INSTALL_DIR"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading ${BIN_NAME} from ${BIN_URL}..."
if command -v curl >/dev/null 2>&1; then
  curl -fsSL "$BIN_URL" -o "${TMP_DIR}/evdl"
  curl -fsSL "$SUMS_URL" -o "${TMP_DIR}/SHA256SUMS.txt" || true
elif command -v wget >/dev/null 2>&1; then
  wget -qO "${TMP_DIR}/evdl" "$BIN_URL"
  wget -qO "${TMP_DIR}/SHA256SUMS.txt" "$SUMS_URL" || true
else
  echo "Neither curl nor wget is installed." >&2
  exit 1
fi

if [ -s "${TMP_DIR}/SHA256SUMS.txt" ]; then
  EXPECTED="$(grep " ${BIN_NAME}\$" "${TMP_DIR}/SHA256SUMS.txt" | awk '{print $1}' | head -n 1 || true)"
  if [ -n "$EXPECTED" ]; then
    if command -v shasum >/dev/null 2>&1; then
      ACTUAL="$(shasum -a 256 "${TMP_DIR}/evdl" | awk '{print $1}')"
    elif command -v sha256sum >/dev/null 2>&1; then
      ACTUAL="$(sha256sum "${TMP_DIR}/evdl" | awk '{print $1}')"
    else
      ACTUAL=""
    fi
    if [ -n "$ACTUAL" ] && [ "$ACTUAL" != "$EXPECTED" ]; then
      echo "SHA-256 mismatch: expected ${EXPECTED}, got ${ACTUAL}" >&2
      exit 1
    fi
  fi
fi

chmod +x "${TMP_DIR}/evdl"
mv -f "${TMP_DIR}/evdl" "${INSTALL_DIR}/evdl"

# Ensure INSTALL_DIR is in shell PATH for future interactive shells
case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    EXPORT_LINE="export PATH=\"${INSTALL_DIR}:\$PATH\""
    for rc in "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.profile"; do
      if [ -f "$rc" ] && ! grep -Fq "$INSTALL_DIR" "$rc" 2>/dev/null; then
        printf '\n# Easy-VDL CLI (evdl)\n%s\n' "$EXPORT_LINE" >> "$rc"
      fi
    done
    ;;
esac

echo "Installed evdl to ${INSTALL_DIR}/evdl"
"${INSTALL_DIR}/evdl" version
