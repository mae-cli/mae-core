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
- **Timeouts policy**: which clocks pause during human approval is not yet a
  written contract. Today the tool-execution timeout starts only after
  approval is granted; classify/plan have their own fixed timeouts.
- **Chunk protocol contract**: written down in the doc comment on
  `pkg/task/chunk.go` (`ChunkType`) — deltas (`ChunkToken`/`ChunkThinking`),
  `ChunkRetract`, complete-replace (`ChunkAnswer`, never concatenated),
  single events, and terminal chunks (`Done`/`Error`). mae-cluster's gRPC
  transport must preserve these semantics.
- **Cancellation UX**: Ctrl-C at an approval prompt currently surfaces a bare
  "context canceled" with no explanation.
