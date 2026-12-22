#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

GO_BIN="${GO_BIN:-$(command -v go || echo /opt/homebrew/bin/go)}"
if [ ! -x "$GO_BIN" ]; then
  echo "❌ 未找到 Go 编译器，请先安装 Go (brew install go)"
  exit 1
fi

VERSION="${1:-0.1.0}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo dev)"
DIST_DIR="$SCRIPT_DIR/dist"
rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR"

TARGETS=(
  "darwin arm64 evdl-darwin-arm64"
  "darwin amd64 evdl-darwin-amd64"
  "linux amd64 evdl-linux-amd64"
  "linux arm64 evdl-linux-arm64"
  "windows amd64 evdl-windows-amd64.exe"
)

echo "🚀 开始交叉编译 evdl CLI v${VERSION} (${COMMIT})..."
for entry in "${TARGETS[@]}"; do
  read -r GOOS GOARCH OUT_NAME <<< "$entry"
  echo "  -> 构建 ${GOOS}/${GOARCH} (${OUT_NAME})..."
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" "$GO_BIN" build \
    -trimpath \
    -ldflags="-s -w -X main.cliVersion=${VERSION} -X main.cliCommit=${COMMIT}" \
    -o "$DIST_DIR/$OUT_NAME" \
    .
done

(cd "$DIST_DIR" && shasum -a 256 evdl-* > SHA256SUMS.txt)
echo "✅ 全平台打包完成，产物列表:"
ls -lh "$DIST_DIR"
