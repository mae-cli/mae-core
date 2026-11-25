# Known issues & limits — v0.1.x

Ship-with limits for the 0.1 release line. Each item is tracked and worked
before/at beta where marked.

## Compute & scheduling
- **RAM awareness / compute management**: placement fails *clearly* when no
  installed model fits the available GPU VRAM / system RAM (see
  `placement.NoFitMemory`), but there is **no scheduler yet** — mae does not
  queue or preempt to make a model fit.
- **Smarter routing / planning / coding quality**: ongoing tuning, not a
  milestone. Use `eval/run.sh` and diff `eval/results/*.jsonl` across
  models/configs to measure.

## Model behavior
- **Planner `think` policy**: thinking is currently forced off for planner and
  title calls; per-node/per-model capability, a config flag and a thinking
  budget cap are not implemented yet. Slow planning on CPU is accepted for now.
- **JSON schemas (`format`) for classifier and planner**: schemas are sent
  (`engine.classifierSchema` / `plannerSchema`), but small models sometimes
  ignore them — the tolerant parsers (`task.ParseClassification`,
  `engine.parsePlan`) are the safety net and cover the observed failures.

## Protocol & UX
- **Timeouts policy**: written down in the doc comment on the
  `toolCallTimeout` const in `pkg/agent/agent.go`. In short: human approval
  is the only unbounded wait (no clock ticks while the prompt is open); the
  2-minute tool-execution clock starts only after approval and covers only
  `tool.Execute`; classify (30s) and plan (5min) phase clocks never span an
  approval because those roles run with no tools; LLM turns have no per-turn
  deadline; model warm-up (5min) runs on a detached background context; the
  run itself has no deadline, only Ctrl-C cancellation.
- **Chunk protocol contract**: written down in the doc comment on
  `pkg/task/chunk.go` (`ChunkType`) — deltas (`ChunkToken`/`ChunkThinking`),
  `ChunkRetract`, complete-replace (`ChunkAnswer`, never concatenated),
  single events, and terminal chunks (`Done`/`Error`). mae-cluster's gRPC
  transport must preserve these semantics.
- **Cancellation UX**: Ctrl-C at an approval prompt currently surfaces a bare
  "context canceled" with no explanation.
