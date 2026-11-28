# Known issues & limits — v0.1.x

Ship-with limits for the 0.1 release line. Each item is tracked and worked
before/at beta where marked.

## Compute & scheduling
- **RAM awareness / compute management**: placement is RAM+VRAM aware and
  **KV-aware**: `fitsHardware` reserves weights + estimated KV cache
  (`ollama.EstimateKVMB` × effective context) against free VRAM + free RAM with
  offload math. The context window is configurable via `num_ctx` (config,
  env `MAE_NUM_CTX`; 0 = built-in 16384) and is what both the fit check and
  Ollama requests use. Transient misses (`NoFitMemory`,
  `NoNodesOnline`) now **queue** instead of failing: the task waits, woken when
  any running task finishes or every 15s (`engine.pickQueued`), with telemetry
  probed on demand at placement time. There is still **no preemption**: a
  running task is never evicted to make room for another.
- **Smarter routing / planning / coding quality**: ongoing tuning, not a
  milestone. Use `eval/run.sh` and diff `eval/results/*.jsonl` across
  models/configs to measure. Current policy: per-step routing picks the best
  (node, model) via `placement.Pick` — memory fit (free VRAM **and** free RAM,
  with offload math in `fitsHardware`) > GPU > warm > size > load. Role
  presets: classifier/title/chat steps prefer light models; the planner and
  coding/reasoning tasks prefer the most capable model that fits. Independent
  plan steps run concurrently (cap `maxParallelPlanSteps` in `engine.runPlan`);
  still missing: a **scheduler** — see above.
- **Model residency & diagnostics**: scoring is warm-first by default, but
  `PreferCapable` roles (planner/coding/reasoning) rank size above warmth
  (`placementScore.betterThan`). Warmed models get `model_keep_alive`
  (config, env `MAE_MODEL_KEEP_ALIVE`, default `30m`; `-1` = forever) so an
  in-flight plan is not evicted by the server's 5m default; idle eviction is
  left to Ollama (VRAM-first spill). System diagnostics are probed on demand at
  placement time (`localNode.SetRefresher`, 2s TTL), not polled periodically.

## Model behavior
- **Planner `think` policy**: implemented. `planner_think` in config.json
  (`auto`|`on`|`off`, env `MAE_PLANNER_THINK`; default `auto` = think iff the
  chosen model supports it, see `engine.resolvePlannerThink`).
  `think_budget_tokens` (env `MAE_THINK_BUDGET_TOKENS`, 0 = unlimited) caps
  streamed thinking per LLM call: on overrun the agent aborts generation
  (`agent.ErrThinkBudget`) and the planner retries once with think off.
  Title generation stays think-off (latency-sensitive, 30s clock). Slow
  planning on CPU is still possible and accepted.
- **JSON schemas (`format`) for classifier and planner**: resolved for v0.1
  by design — schemas are sent (`engine.classifierSchema` / `plannerSchema` /
  `titleSchema` via `Spec.Format`) *and* the tolerant parsers
  (`task.ParseClassification`, `engine.parsePlan`) are the contract: they
  extract the JSON object from prose/fences and cover the observed small-model
  failures. No further work planned before v0.1.

## Storage
- **Schema hygiene, parked for mae-cluster**: `task_steps` has no read/write
  path at all, `models` is write-only (`store/model.go` inserts, nothing
  selects), and `node_inventory` is only touched by the v2 migration.
  `DeriveCategory` also exists in both `pkg/task` and `pkg/placement`.
  Left as-is until mae-cluster defines the remote-node storage contract;
  schema changes then go through `store.Migrate` (PRAGMA user_version).

## Build & packaging
- **gVisor runsc asset (Linux-only)**: `pkg/tools/assets/gvisor.tar.zstd` is a
  local, gitignored artifact. Fresh clones now build fine (the assets dir
  embeds the checked-in `extensions.json`); on Linux, sandboxed execution
  fails with a clear "not embedded" error until you place the real archive
  there — `eval/build.sh` checks for it. On macOS gVisor is never used
  (runsc is a Linux binary), so the asset is not required there and the
  sandbox runs on podman's default runtime inside the podman machine VM;
  CI exercises the darwin path on `macos-latest`.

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
- ~~**Cancellation UX**: Ctrl-C at an approval prompt surfaces a bare "context
  canceled"~~ — resolved: `requireApproval` propagates `ctx.Err()` unwrapped
  and the CLI prints "interrupted — task cancelled before it finished" and
  exits via `errUserInterrupted` (see `cmd/turn.go`).
