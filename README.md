# mae-core

[![Version](https://img.shields.io/badge/version-v0.1.0--beta.1-orange)](https://github.com/mae-cli/mae-core/releases/tag/v0.1.0-beta.1)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue)](LICENSE)

**mae** (Multi Agent Engine) is a CLI-only orchestration engine written in Go. Give it a plain-language task and it routes it to the best local [Ollama](https://ollama.com) model, plans multi-step work, runs it in a sandbox, and streams back the answer.

📖 **Docs & website: [mae-cli.com](https://mae-cli.com)**

Once installed, run a task with `mae run`:

```bash
mae run "List the files in the workspace"
mae run -i  # interactive chat
mae run -c "add a retry to the fetch call"  # continue last conversation
```

For the full list of commands and flags, see the [docs](https://mae-cli.com/docs?page=core-overview).

## Why mae?

- **Smart routing:** picks the right local model per task, and only ever picks one that actually fits your memory.
- **Multi-step planning:** breaks bigger jobs into a dependency graph and runs independent steps in parallel.
- **Sandboxed execution:** code runs in podman (+ gVisor on Linux), never directly on your machine.
- **Asks before it acts:** destructive tool calls need your approval, every time.
- **Pipe-friendly:** stdout is only the answer. All progress goes to stderr, so `mae run ... | jq` just works.
- **Extensible:** attach any [MCP](https://modelcontextprotocol.io) tool server with `mae mcp add`.

## Install

```bash
curl -sSL https://get.mae-cli.com | sh
```

**Requires:**

- **[Ollama](https://ollama.com/download)**, running locally with at least one model pulled (browse the [model library](https://ollama.com/library), then e.g. `ollama pull <model>`).
- **[Podman](https://podman.io/docs/installation)** for sandboxed code execution:
  - **Linux:** rootless podman.
  - **macOS:** a running podman machine (`podman machine init && podman machine start`).

On an interactive first `mae run`, mae offers to install/start missing prerequisites after a `y/N` confirmation per step. Headless runs never auto-install: a missing ollama is a hard error with instructions, a missing podman only disables sandboxed tools (warning).

Configuration lives in `~/.mae/config.json`. See the [configuration docs](https://mae-cli.com/docs?page=core-config) for all options.

## mae-cluster

Need more than one machine? **mae-cluster** extends mae-core with remote worker nodes over gRPC, so tasks can be placed on the best node across your fleet. Learn more or get it at **[mae-cli.com](https://mae-cli.com/docs?page=cluster-overview)**.

## Contributing

Contributions to mae-core are welcome, whether that's bug reports, ideas, docs fixes, or pull requests.

- **Found a bug or have an idea?** [Open an issue](../../issues).
- **Want to send a PR?** For anything bigger than a small fix, open an issue first so we can agree on the approach.
- **Before you push,** make sure the gate passes (CI runs it on every PR):

  ```bash
  go build ./... && go vet ./... && go test -count=1 ./...
  ```

By contributing, you agree your work is licensed under Apache 2.0.

## License

mae-core is released under the [Apache License 2.0](LICENSE).
