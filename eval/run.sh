#!/usr/bin/env bash
# Eval harness for mae-core (v0.1 checklist item).
#
# Runs each prompt in eval/prompts.json through the mae CLI (with --yes, since
# headless runs have no human to approve destructive calls) against the
# LOCAL ollama + podman stack, recording classification, placement, tool
# usage, steps, latency and pass/fail into eval/results/<timestamp>.jsonl.
#
# Usage:
#   go build -o bin/mae ./cmd/mae
#   MAE_BIN=bin/mae eval/run.sh [path/to/prompts.json]
#
# Requires: ollama running locally, the mae binary built (with the real
# gvisor asset), and a fresh MAE_HOME to keep runs isolated:
#   MAE_HOME=$(mktemp -d) MAE_BIN=bin/mae eval/run.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
MAE_BIN="${MAE_BIN:-$HERE/../bin/mae}"
PROMPTS="${1:-$HERE/prompts.json}"
OUT_DIR="$HERE/results"
mkdir -p "$OUT_DIR"
OUT="$OUT_DIR/$(date -u +%Y%m%dT%H%M%SZ).jsonl"

command -v python3 >/dev/null || { echo "python3 required"; exit 1; }
if [ ! -x "$MAE_BIN" ]; then
  echo "mae binary not found/executable at $MAE_BIN" >&2
  echo "build it first (needs the real gVisor asset for run_code/run_file):" >&2
  echo "  eval/build.sh            # checks your local gvisor.tar.zstd, go build -o bin/mae" >&2
  echo "  MAE_BIN=bin/mae eval/run.sh" >&2
  echo "also make sure ollama is running locally with a model pulled" >&2
  exit 1
fi

python3 - "$MAE_BIN" "$PROMPTS" "$OUT" <<'PYEOF'
import json, subprocess, sys, time

mae, prompts_path, out_path = sys.argv[1], sys.argv[2], sys.argv[3]
prompts = json.load(open(prompts_path))
results = []

for p in prompts:
    t0 = time.time()
    try:
        r = subprocess.run(
            [mae, "run", "--no-color", "-v", "--yes", p["prompt"]],
            capture_output=True, text=True, timeout=600,
        )
        output = r.stdout + r.stderr
        # Outcome over process: pass depends on the answer, not on whether
        # every plan step succeeded. expect substring must appear in the
        # stdout answer; without expect, any non-empty answer passes.
        answer = r.stdout
        expect = p.get("expect", "")
        if expect:
            ok = expect in answer
        else:
            ok = bool(answer.strip())
        rec = {
            "id": p["id"], "prompt": p["prompt"],
            "latency_ms": round((time.time() - t0) * 1000),
            "exit": r.returncode, "pass": ok,
            "status_lines": [l for l in output.splitlines() if "classified:" in l or "placed:" in l or "plan:" in l or "tools:" in l],
            "output_tail": output[-2000:],
        }
    except subprocess.TimeoutExpired:
        rec = {"id": p["id"], "prompt": p["prompt"], "latency_ms": 600000, "exit": "timeout", "pass": False, "status_lines": [], "output_tail": ""}
    results.append(rec)
    print(f"[{'PASS' if rec['pass'] else 'FAIL'}] {rec['id']} ({rec['latency_ms']}ms)", flush=True)

with open(out_path, "w") as f:
    for rec in results:
        f.write(json.dumps(rec) + "\n")

passed = sum(1 for r in results if r["pass"])
print(f"\n{passed}/{len(results)} passed -> {out_path}")
sys.exit(0 if passed == len(results) else 1)
PYEOF
