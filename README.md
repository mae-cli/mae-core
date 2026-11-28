<div align="center">

# mae-core

**Multi Agent Engine: a local-first, CLI-only orchestration engine for Ollama models.**

Give it a plain-language task. It classifies the work, routes it to the best local model, plans multi-step jobs, runs them in a sandbox, and streams back the answer.

[![Go](https://img.shields.io/badge/Go-%E2%89%A5%201.27.1-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![Ollama](https://img.shields.io/badge/runs%20on-Ollama-000000)](https://ollama.com)
[![Website](https://img.shields.io/badge/docs-mae--cli.com-blue)](https://mae-cli.com)

[Website & Docs](https://mae-cli.com) · [Quick start](#quick-start) · [How it works](#how-a-task-flows) · [Configuration](#configuration) · [mae-cluster](#scaling-out-mae-cluster)

</div>

---

## What is mae?

`mae` is a single Go binary that turns a sentence into finished work using models running on your own machine:

- **Routes** each task to the right local Ollama model (light models for chat, capable ones for coding and reasoning).
- **Plans** multi-step work as a dependency graph and runs independent steps in parallel.
- **Executes** with sandboxed tools (podman + gVisor on Linux, podman machine on macOS).
- **Asks first** before anything destructive, with approval per call.
- **Pipes cleanly**: stdout carries only the answer, and all progress goes to stderr.

`mae-core` is the single-node core. For remote worker nodes over gRPC, see [mae-cluster](#scaling-out-mae-cluster).

Full documentation lives at **[mae-cli.com](https://mae-cli.com)**.

## Quick start

```bash
# Build
eval/build.sh                 # or: go build -o bin/mae ./cmd/mae

# Run
mae run "List the files in the workspace"                 # one-shot task
mae run -i                                               # interactive chat
mae run -c "add a retry to the fetch call"               # continue last conversation
mae run --yes "create report.txt and summarise it"       # headless: auto-approve destructive calls
mae chats list                                           # past conversations
mae mcp add fetch -- uvx mcp-server-fetch                # attach an MCP tool server
```

> **Linux build note:** the embedded gVisor runtime (`pkg/tools/assets/gvisor.tar.zstd`) is a local, gitignored artifact. Place it there before building; `eval/build.sh` checks for it. On macOS gVisor is unused and not required.

### Requirements

| Requirement                  | Notes                                                                 |
| ---------------------------- | --------------------------------------------------------------------- |
| Go ≥ 1.27.1                  | To build from source                                                  |
| [Ollama](https://ollama.com) | Running, with at least one model pulled                               |
| podman                       | Needed for sandboxed execution (`run_code`, `run_file`, `shell_exec`) |

- **Linux:** rootless podman with gVisor.
- **macOS:** a running `podman machine`. gVisor is Linux-only and is skipped; the sandbox uses podman's default runtime inside the VM.

### Piping

stdout carries **only the answer**. Status, tool calls, model loads, sandbox setup and warnings all go to stderr, so piping is safe:

```bash
mae run "summarise this repo's open TODOs as JSON" | jq
```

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

## Features

### Routing & scheduling

- **Classification:** a light model maps the goal to `chat | coding | reasoning | sysadmin` plus `multi_step`. A code gate (`looksMultiStep` / `hasSequencing`) forces planning for explicitly sequential goals ("first … then …") and vetoes it for trivial ones.
- **Per-role model choice:** `placement.Pick` scores candidates lexicographically: memory **fit** > GPU > (warm | capable, role-dependent) > size > least-loaded > VRAM headroom. Classifier, title and chat steps prefer light models. The planner and coding/reasoning steps prefer the most capable model that fits (`PreferCapable` outranks warmth for those roles).
- **Honest memory fit:** `fitsHardware` reserves **weights + KV cache** (estimated from params × `num_ctx`) against free VRAM + free RAM, with GPU-offload math. A model that doesn't fit is never picked silently.
- **Scheduler queue:** transient misses (`NoFitMemory`, `NoNodesOnline`) queue the task instead of failing. It wakes when any running task finishes or every 15 s. There is no preemption: running tasks are never evicted to make room. Ollama owns eviction and spill (VRAM-first).
- **Residency:** warm models win by default for fast time-to-first-token. `model_keep_alive` keeps a warmed model hot through a plan (`30m` default; `-1` forever; sent on every request).
- **Diagnostics on demand:** no periodic polling. Telemetry is probed at placement time (2 s TTL), so parallel plan steps share one probe.
- **Parallel plans:** independent steps (per the DAG) run concurrently, capped at 4.

### Planning & agent loop

- Plans are ≤ 6 steps with dependencies. Each step's tools are derived from its role (plus `find_tools` for MCP). Steps never see the original request, only their goal and dependency results.
- 2 attempts per step. On final-step failure, the last completed step's result is returned with a caveat (plan status `partial`): outcomes over process.
- **Repeat-call guard:** the 2nd identical tool call (same tool + canonicalised args) is nudged with a tool error; the 3rd fails the step. An empty final answer after tool calls falls back to the last successful tool result.
- **Planner thinking** is configurable via `planner_think` (`auto` | `on` | `off`) plus per-model capability, with a `think_budget_tokens` cap that aborts runaway thinking and retries once with thinking off.

### Safety (human-in-the-loop)

- Destructive tool calls (writes, deletes, git commit, shell, destructive MCP tools) require approval **per call**. `[a]lways` is never offered or stored for destructive calls.
- MCP tools **fail closed**: `Destructive() == true` unless allowlisted as read-only.
- `-y` / `--yes` auto-approves each destructive call once for headless runs (and logs it). Without a TTY and without `-y`, destructive calls are denied.
- Workspaces are isolated under `allowed_root` (`~/.mae/workspaces/<chat-id>` by default), never the repo you launched mae from.
- Sandboxed execution with per-tool timeouts. Tool output is truncated on rune boundaries, and history sent to the model is capped at ¾ of its context window.

### UX

Status lines, tool lifecycle, `thinking...` (with `-v`), model loads (`loading model X...`) and sandbox/image-pull progress (`sandbox: preparing image ...`) all go to stderr. Ctrl-C at an approval prompt prints `interrupted — task cancelled before it finished`.

### Storage

SQLite with `PRAGMA user_version` migrations (`store.Migrate`), WAL mode and single-writer serialisation. Crash recovery marks interrupted tasks and plans on startup. Conversations, messages, tasks, plans and steps all persist (continue with `mae run -c`).

## CLI reference

```
mae run [task] [--chat ID | -c] [-i] [-v] [--debug] [-y]
mae chats list [--trash] | rm <id>... [--hard] [-y]
mae mcp add <name> [--env K=V] [--force] -- <command> [args...]
mae mcp remove <name> | list
```

Aliases: `chats` = `history`, `list` = `ls`, `chats rm` = `delete`, `mcp remove` = `rm`.

Global flag: `--no-color`

## Configuration

Config lives at `~/.mae/config.json`. Parsing is strict: unknown keys, trailing data and future versions are errors (syntax errors report line:column), and the file must not be group- or world-writable (`secrets.json` is stricter: no group/other access at all).

```json
{
  "version": 1,
  "server": { "port": 50051 },
  "allowed_root": "",
  "no_color": false,
  "mcp_servers": [
    { "name": "fetch", "command": "uvx", "args": ["mcp-server-fetch"] }
  ],
  "planner_think": "auto",
  "think_budget_tokens": 0,
  "model_keep_alive": "30m",
  "num_ctx": 0
}
```

| Key                   | Default             | Meaning                                                                          |
| --------------------- | ------------------- | -------------------------------------------------------------------------------- |
| `server.port`         | none                | API port (env `MAE_PORT` / `API_PORT` win)                                       |
| `allowed_root`        | `~/.mae/workspaces` | Workspace root (env `MAE_ALLOWED_ROOT`)                                          |
| `no_color`            | `false`             | Also `NO_COLOR` / `MAE_NO_COLOR`                                                 |
| `mcp_servers`         | `[]`                | MCP tool servers, opt-in                                                         |
| `planner_think`       | `"auto"`            | `auto` / `on` / `off`; env `MAE_PLANNER_THINK`                                   |
| `think_budget_tokens` | `0` (unlimited)     | Thinking cap per LLM call; env `MAE_THINK_BUDGET_TOKENS`                         |
| `model_keep_alive`    | `"30m"`             | Ollama `keep_alive`; `-1` = forever; env `MAE_MODEL_KEEP_ALIVE`                  |
| `num_ctx`             | `0` (= 16384)       | Context window sent to Ollama and used for the KV-fit reserve; env `MAE_NUM_CTX` |

`MAE_HOME` overrides `~/.mae` (must be an absolute path).

## Scaling out: mae-cluster

`mae-core` runs everything on one node. **mae-cluster** extends it with remote worker nodes over gRPC, so placement can pick the best `(node, model)` pair across your whole fleet.

mae-cluster is available at **[mae-cli.com](https://mae-cli.com)**, along with documentation and purchase details.

The wire contracts it relies on are written down in code (see [Protocol contracts](#protocol-contracts)).

## Evaluation

```bash
eval/build.sh                 # check gvisor asset + build bin/mae
MAE_BIN=bin/mae eval/run.sh   # runs eval/prompts.json headless (--yes), outcome-based
```

A prompt passes when its expected substring appears in the stdout answer. Results land in `eval/results/<timestamp>.jsonl` (gitignored). Re-run on every config or model change and diff the files.

## Protocol contracts

Load-bearing for the gRPC transport used by mae-cluster, and documented in code:

- **Chunk stream:** see the doc comment on `task.ChunkType` (`pkg/task/chunk.go`). It defines which chunk types are deltas (`ChunkToken` / `ChunkThinking` / `ChunkRetract`), complete-replace (`ChunkAnswer`, never concatenated), single events, and terminal (`Done` / `Error` → EOF).
- **Timeouts & approval clocks:** see the doc comment on `toolCallTimeout` (`pkg/agent/agent.go`). Approval waits are unbounded and pause all clocks. The 2 min tool clock starts after approval. The classify (30 s) and plan (5 min) phase clocks never span approvals.

## Development

```bash
go build ./... && go vet ./... && go test -count=1 ./...   # the gate (CI runs it per PR)
```

CI (`.github/workflows/ci.yml`) runs on every PR, and releases build on `v*` tags.

See [KNOWN_ISSUES.md](KNOWN_ISSUES.md) for ship-with limits and parked items.

## Links

- 🌐 **Website & docs:** [mae-cli.com](https://mae-cli.com)
- 🧩 **mae-cluster:** [mae-cli.com](https://mae-cli.com)
- 🐛 **Known issues:** [KNOWN_ISSUES.md](KNOWN_ISSUES.md)
