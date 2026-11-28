# mae-core

**mae** (Multi Agent Engine) is a CLI-only orchestration engine written in Go. It takes a
plain-language task, classifies it, routes it to the best local [Ollama](https://ollama.com)
model, plans multi-step work, executes it with sandboxed tools, and streams the result.
Execution is containerised with **podman + gVisor** on Linux; on macOS gVisor is
Linux-only, so the sandbox runs on podman's default runtime inside the **podman
machine VM** instead. State lives in **SQLite**; the CLI is
built with **cobra**.

`mae-core` is the single-node core. `mae-cluster` (separate repo) extends it with remote
worker nodes over gRPC — the wire contracts it needs are written down in code (see
[Protocol contracts](#protocol-contracts-for-mae-cluster)).

## Quick start

```bash
# build (on Linux the embedded gVisor runsc, pkg/tools/assets/gvisor.tar.zstd,
# is a local gitignored artifact — place it there first; eval/build.sh checks
# for it. On macOS gVisor is unused and not required)
eval/build.sh                 # or: go build -o bin/mae ./cmd/mae

mae run "List the files in the workspace"                 # one-shot task
mae run -i                                               # interactive chat
mae run -c "add a retry to the fetch call"               # continue last conversation
mae run --yes "create report.txt and summarise it"       # headless: auto-approve destructive calls
mae chats list                                           # past conversations
mae mcp add fetch -- uvx mcp-server-fetch                # attach an MCP tool server
```

Requires: Go ≥ 1.27.1, a running `ollama` with at least one model pulled, and podman
for sandboxed code execution (`run_code` / `run_file` / `shell_exec`): rootless
with gVisor on Linux, or a running `podman machine` on macOS (gVisor is
Linux-only and is skipped there).

stdout carries **only the answer**; all progress (status, tool calls, model loads,
sandbox setup, warnings) goes to stderr, so `mae run ... | jq` style piping is safe.

## How a task flows

```
mae run "..."                     cobra CLI (cmd/)
  └─ chat.Service.Run            conversation + persistence (pkg/chat)
      └─ manager.SubmitTask      crash recovery, registry, SQLite (pkg/manager)
          └─ engine.Run           orchestration (pkg/engine)
              ├─ classify        LLM JSON → category + multi_step (+ code gate)
              ├─ plan (if multi) ≤6 steps, DAG deps, role-derived tools, 2 attempts
              ├─ placement       Pick best (node, model): see Routing below
              └─ dispatch → runner.local → task.Execute → agent loop (pkg/agent)
                    └─ tools      session-scoped, sandboxed; chunks stream back
  └─ answer on stdout, status on stderr
```

Every step of execution is a stream of `task.Chunk` values back to the CLI.

## Core features

### Routing & scheduling (multi-model)
- **Classification**: a light model maps the goal to `chat | coding | reasoning | sysadmin`
  plus `multi_step`. A code gate (`looksMultiStep`/`hasSequencing`) forces planning for
  explicitly sequential goals ("first … then …") and vetoes it for trivial ones.
- **Per-role model choice**: `placement.Pick` scores candidates lexicographically —
  memory **fit** > GPU > (warm | capable, role-dependent) > size > least-loaded > VRAM headroom.
  Classifier/title/chat steps prefer light models; planner and coding/reasoning prefer the
  most capable model that fits (`PreferCapable` outranks warmth for those roles).
- **Honest memory fit**: `fitsHardware` reserves **weights + KV cache** (estimated from
  params × `num_ctx`) against free VRAM + free RAM with GPU-offload math. A model that
  doesn't fit is never picked silently.
- **Scheduler queue**: transient misses (`NoFitMemory`, `NoNodesOnline`) queue the task —
  woken when any running task finishes or every 15 s — instead of failing. No preemption:
  running tasks are never evicted to make room. Ollama owns eviction/spill (VRAM-first).
- **Residency**: warm models win by default (fast TTFT); `model_keep_alive` keeps a warmed
  model hot through a plan (`30m` default; `-1` forever; sent on every request).
- **Diagnostics on demand**: no periodic polling — telemetry is probed at placement time
  (2 s TTL), so parallel plan steps share one probe.
- **Parallel plans**: independent steps (per the DAG) run concurrently, cap 4.

### Planning & agent loop
- Plans are ≤ 6 steps with dependencies; each step's tools are derived from its role
  (+ `find_tools` for MCP). Steps never see the original request, only their goal + dep results.
- 2 attempts per step; on final-step failure the last completed step's result is returned
  with a caveat (plan status `partial`) — outcomes over process.
- Repeat-call guard: the 2nd identical tool call (same tool + canonicalised args) is nudged
  with a tool error, the 3rd fails the step. An empty final answer after tool calls falls
  back to the last successful tool result.
- Planner thinking is configurable: `planner_think` (`auto`|`on`|`off`) + per-model
  capability, with a `think_budget_tokens` cap that aborts runaway thinking and retries
  once with think off.

### Safety (HITL)
- Destructive tool calls (writes, deletes, git commit, shell, destructive MCP tools) require
  approval per call. `[a]lways` is never offered/stored for destructive calls. MCP tools
  fail closed (`Destructive() == true` unless allowlisted read-only).
- `-y/--yes` auto-approves each destructive call once for headless runs (logged); without a
  TTY and without `-y`, destructive calls are denied.
- Workspaces are isolated under `allowed_root` (`~/.mae/workspaces/<chat-id>` by default) —
  never the repo you launched mae from.
- Sandboxed execution (podman + gVisor on Linux; podman's default runtime in the machine
  VM on macOS) with per-tool timeouts; tool output is truncated on
  rune boundaries; history sent to the model is capped to ¾ of the model's context window.

### UX
- Status lines, tool lifecycle, `thinking...` (with `-v`), model loads (`loading model X...`)
  and sandbox/image-pull progress (`sandbox: preparing image ...`) all on stderr; Ctrl-C at an
  approval prompt prints `interrupted — task cancelled before it finished`.

### Storage
- SQLite with `PRAGMA user_version` migrations (`store.Migrate`), WAL, single-writer
  serialisation; crash recovery marks interrupted tasks/plans on startup; conversations,
  messages, tasks, plans and steps persist (continue with `mae run -c`).

## CLI reference

```
mae run [task] [--chat ID | -c] [-i] [-v] [--debug] [-y]
mae chats list | rm <id>... [--hard]
mae mcp add <name> [--env K=V] [--force] -- <command> [args...]
mae mcp remove <name> | list
```

Global: `--no-color`.

## Configuration

`~/.mae/config.json` (strict: unknown keys / trailing data / future versions are errors;
line:column reported on syntax errors; files must not be group/world-accessible):

```json
{
  "version": 1,
  "server": { "port": 50051 },
  "allowed_root": "",
  "no_color": false,
  "mcp_servers": [{ "name": "fetch", "command": "uvx", "args": ["mcp-server-fetch"] }],
  "planner_think": "auto",
  "think_budget_tokens": 0,
  "model_keep_alive": "30m",
  "num_ctx": 0
}
```

| key | default | meaning |
|---|---|---|
| `server.port` | — | API port (env `MAE_PORT` / `API_PORT` win) |
| `allowed_root` | `~/.mae/workspaces` | workspace root (env `MAE_ALLOWED_ROOT`) |
| `no_color` | `false` | also `NO_COLOR` / `MAE_NO_COLOR` |
| `mcp_servers` | `[]` | MCP tool servers, opt-in |
| `planner_think` | `"auto"` | `auto`/`on`/`off`; env `MAE_PLANNER_THINK` |
| `think_budget_tokens` | `0` (unlimited) | thinking cap per LLM call; env `MAE_THINK_BUDGET_TOKENS` |
| `model_keep_alive` | `"30m"` | Ollama keep_alive; `-1` = forever; env `MAE_MODEL_KEEP_ALIVE` |
| `num_ctx` | `0` = 16384 | context window sent to Ollama + KV fit reserve; env `MAE_NUM_CTX` |

`MAE_HOME` overrides `~/.mae` (must be absolute).

## Evaluation

```bash
eval/build.sh                 # check gvisor asset + build bin/mae
MAE_BIN=bin/mae eval/run.sh   # runs eval/prompts.json headless (--yes), outcome-based
                              # pass = expected substring in stdout answer
```

Results land in `eval/results/<timestamp>.jsonl` (gitignored) — re-run on every
config/model change and diff the files.

## Protocol contracts for mae-cluster

Written down in code, load-bearing for the future gRPC transport:
- **Chunk stream**: doc comment on `task.ChunkType` (`pkg/task/chunk.go`) — which chunk
  types are deltas (`ChunkToken`/`ChunkThinking`/`ChunkRetract`), complete-replace
  (`ChunkAnswer`, never concatenated), single events, and terminal (`Done`/`Error` → EOF).
- **Timeouts & approval clocks**: doc comment on `toolCallTimeout` (`pkg/agent/agent.go`) —
  approval waits are unbounded and pause all clocks; the 2 min tool clock starts after
  approval; classify 30 s / plan 5 min phase clocks never span approvals.

## Development

```bash
go build ./... && go vet ./... && go test -count=1 ./...   # the gate (CI runs it per PR)
```

CI (`.github/workflows/ci.yml`) runs on every PR; releases build on `v*` tags.
See [KNOWN_ISSUES.md](KNOWN_ISSUES.md) for ship-with limits and parked items.
