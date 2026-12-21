# delegate

CLI for multi-agent coding workflows on top of [opencode](https://opencode.ai) (v2 or newer).

An orchestrator agent splits a task into numbered handoffs (T1, T2, ...). Each worker runs in its
own git worktree and multiplexer tab with a diff viewer next to it. Workers never commit. You
review the diff, tell the orchestrator "accept T3", and it commits the work and closes the tab.

Status: early development. See [docs/PLAN.md](docs/PLAN.md).

## Development

Requires Go, tmux and opencode v2+. With Nix: `nix develop` (or `direnv allow`).

```sh
make build   # bin/delegate
make test
make lint
```

## Layout

- `cmd/delegate`: entry point
- `internal/cli`: cobra commands
- `internal/config`: `.delegate/config.yaml`
- `internal/templates`: default agent definitions and commit rules written by `delegate init`
- `docs/`: plan and design notes
