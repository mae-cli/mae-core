#!/usr/bin/env bash
# Builds bin/mae. The embedded gVisor runsc (pkg/tools/assets/gvisor.tar.zstd)
# is a local, gitignored artifact — you must already have it in place;
# this script only checks it is there and builds.
#
# Usage: eval/build.sh && MAE_BIN=bin/mae eval/run.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$HERE/.."
ASSET="$ROOT/pkg/tools/assets/gvisor.tar.zstd"

if [ ! -s "$ASSET" ]; then
  echo "missing or empty $ASSET" >&2
  echo "the embedded gVisor runsc is a local gitignored artifact — place your" >&2
  echo "gvisor.tar.zstd there first (runsc at the tar root), then re-run." >&2
  exit 1
fi

cd "$ROOT"
mkdir -p bin
go build -o bin/mae ./cmd/mae
echo "built $ROOT/bin/mae"
