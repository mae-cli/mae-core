#!/usr/bin/env bash
# Builds bin/mae. The embedded gVisor runsc (pkg/tools/assets/gvisor.tar.zstd)
# is a local, gitignored artifact — you must already have it in place on
# Linux; on macOS gVisor is not used (containers run in the podman machine
# VM), so the asset is not required there.
#
# Usage: eval/build.sh && MAE_BIN=bin/mae eval/run.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$HERE/.."
ASSET="$ROOT/pkg/tools/assets/gvisor.tar.zstd"

if [ "$(uname -s)" != "Darwin" ] && [ ! -s "$ASSET" ]; then
  echo "missing or empty $ASSET" >&2
  echo "the embedded gVisor runsc is a local gitignored artifact — place your" >&2
  echo "gvisor.tar.zstd there first (runsc at the tar root), then re-run." >&2
  echo "(skipped on macOS, where gVisor is not used)." >&2
  exit 1
fi

cd "$ROOT"
mkdir -p bin
go build -o bin/mae ./cmd/mae
echo "built $ROOT/bin/mae"
