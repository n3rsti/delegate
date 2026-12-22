Check docs and plans from ./docs/ before working.

## Project
- Go CLI, module `github.com/n3rsti/delegate`. cobra for commands, `go.yaml.in/yaml/v3` for config.
- Entry point `cmd/delegate`, everything else under `internal/`.
- Default agents (orchestrator, worker, researcher) and commit rules live in
  `internal/templates/` and are embedded into the binary. Agent files are Go text/templates:
  `{{ .Model }}` is filled in by `delegate init` from `.delegate/config.yaml`.

## Checks
- `make build`, `make test` and `make lint` must pass before handing work back.
- Run `gofmt` on changed files.

## Commits
Use conventional commits notation
