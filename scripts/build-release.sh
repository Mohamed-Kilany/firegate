#!/usr/bin/env bash
# Cross-compile FireGate for Windows/macOS/Linux (amd64+arm64) with checksums.
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always 2>/dev/null || echo dev)}"
OUT="dist"
rm -rf "$OUT" && mkdir -p "$OUT"
for target in windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  bin="firegate"; [ "$os" = "windows" ] && bin="firegate.exe"
  dir="$OUT/firegate_${os}_${arch}"
  mkdir -p "$dir"
  echo "building $os/$arch"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$VERSION" -o "$dir/$bin" ./cmd/firegate
  cp README.md LICENSE "$dir/"
  (cd "$OUT" && tar czf "firegate_${os}_${arch}.tar.gz" "firegate_${os}_${arch}")
  rm -rf "$dir"
done
(cd "$OUT" && sha256sum *.tar.gz > checksums.txt)
echo "release artifacts in $OUT (version $VERSION):"
ls -lh "$OUT"
