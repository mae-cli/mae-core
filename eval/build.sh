#!/usr/bin/env bash
# Builds bin/mae with the REAL embedded gVisor runsc, which run_code/run_file
# need at runtime (a fresh clone only has the gitignored placeholder slot).
#
# Usage: eval/build.sh [gvisor-release]     (default release: latest)
# Then:  MAE_BIN=bin/mae eval/run.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$HERE/.."
RELEASE="${1:-latest}"

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64)        GARCH=x86_64 ;;
  aarch64|arm64) GARCH=arm64 ;;
  *) echo "unsupported arch: $ARCH" >&2; exit 1 ;;
esac

ASSET="$ROOT/pkg/tools/assets/gvisor.tar.zstd"
mkdir -p "$ROOT/.gvisor" "$ROOT/pkg/tools/assets" "$ROOT/bin"

if [ ! -s "$ASSET" ]; then
  echo "fetching gVisor runsc (release=${RELEASE}, arch=${GARCH})..."
  curl -fsSL "https://storage.googleapis.com/gvisor/releases/release/${RELEASE}/${GARCH}/runsc" \
    -o "$ROOT/.gvisor/runsc"
  chmod +x "$ROOT/.gvisor/runsc"
  tar --zstd -cf "$ASSET" -C "$ROOT/.gvisor" runsc
  echo "packed $ASSET"
else
  echo "using existing $ASSET"
fi

cd "$ROOT"
go build -o bin/mae ./cmd/mae
echo "built $ROOT/bin/mae"
