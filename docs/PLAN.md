# delegate — Project Plan

> Status: draft. Items marked **(proposed)** are suggestions not yet confirmed. Changes are expected and decisions can be questioned

## 1. Goal

`delegate` is a CLI tool that sets up and runs **multi-agent coding workflows** inside a project,
inspired by Mitchell Hashimoto's "software factory" workflow.

The flow in one paragraph: an orchestrator agent breaks a large task into numbered handoffs
(T1, T2, ...), each small enough to review in one sitting. It dispatches the handoffs that can
run in parallel. Each worker gets its own git worktree and its own multiplexer tab, with a diff
viewer split next to it. Workers never commit. The human reviews the diff and tells the
orchestrator "accept T3". The orchestrator then commits the work following the project's commit
rules, closes the tab, and writes follow-up handoffs if the report calls for them.

### In scope (MVP)
- Per-project setup (`delegate init`)
- Built-in agent roles: orchestrator, worker, researcher
- tmux as the only multiplexer
- opencode (v2 or newer) as the agent runtime
- A small set of CLI commands (section 5): create handoffs, dispatch, show state, close

### Out of scope (for now)
- Rex and other multiplexers (keep the `Multiplexer` interface so they can be added)
- Prompt library (section 6) and the reviewer role
- Saving research notes
- Tracking review states (report submitted, accepted): the human looks at the diff and the
  report file, and approves in the chat
- Global (user-level) configuration
- Agent runtimes other than opencode, and opencode versions older than v2
- Running workers on multiple machines / load balancing
- Pushing to remotes (the tool never pushes)
- Detecting automatically that a worker is done (the human tells the orchestrator)
- GUI / TUI dashboard

## 2. Agent roles

### Orchestrator
- Writes a plan and splits it into numbered handoffs, each reviewable in one sitting
- Marks which handoffs depend on others, and dispatches the ones that can run in parallel
- Talks to the human: the human approves work by writing e.g. "accept T3" in the orchestrator session
- On approval: commits the worker's changes to the branch named in the handoff, using the
  commit rules, then closes the worker's tab
- Reads reports and, when they mention follow-ups or improvements, writes new handoffs

### Worker
- Implements exactly one handoff inside its own worktree
- **Never commits.** Leaves all changes unstaged so the human can review them
- Writes a report when done: what changed, how it was verified, follow-ups, known issues

### Researcher
- Investigates complex or detailed topics (libraries, APIs, existing code)
- For now it is only a read-only opencode subagent the orchestrator calls directly. Saving
  research notes and a `delegate research` command are deferred.

### Reviewer (later, proposed)
- After the human accepts a handoff, runs an adversarial review (correctness, performance
  claims, missed improvements) before the orchestrator commits. Mitchell's setup does this.

## 3. Core concepts

### Handoff
A unit of work given to a worker. IDs follow the `T<number>` pattern so they are easy to type
("accept T5"). **(proposed)** Markdown file with YAML frontmatter:

```markdown
---
id: T3
title: Add tmux backend
status: pending        # pending | running | done | rejected
target_branch: feature/multiplexer   # where the orchestrator commits after approval
depends_on: [T1]
---
## Task
## Acceptance criteria
## Context / relevant files
## How to verify (tests, benchmarks to run)
```

### Report
A plain markdown file the worker writes to `.delegate/reports/<id>-<slug>.md` (absolute path given
in its prompt) when it is finished. No command, no status change. Contains: summary of changes,
files touched, how it was verified (including benchmark results if the handoff asked for them),
follow-ups and known issues.

### Task lifecycle
```
pending → running → done       (committed, tab closed)
                  → rejected   (worktree discarded)
```
Status is stored in the handoff file's frontmatter. Only the orchestrator's commands change it
(`dispatch`, `close`, `reject`), and they run one at a time, so no locking is needed. Workers
never touch status. `delegate status` shows "report ready" for a running handoff whose report
file exists.

### Workspace isolation
Each worker runs in its own **git worktree** on its own branch `agent/<id>-<slug>`, created from a
base ref (default `HEAD`). `delegate dispatch` creates the worktree *before* opening the tab, so
the diff viewer never has to wait for the directory to appear.

Worktrees live **next to the repo, not inside it**: `../<repo>-wt/<id>-<slug>/`. Reasons:
- opencode merges `opencode.json(c)` files from the current folder up to `/`. One
  `../<repo>-wt/opencode.jsonc` with `{ "default_agent": "worker" }` makes every worker start as
  the worker agent, while the main repo keeps the orchestrator as its default.
- Tools run in the main repo (search, tests, file watchers) don't see copies of the code.

### Committing approved work
The worker's changes sit unstaged in its worktree on `agent/<id>-<slug>`. Writing commits needs
judgment (how to split them, what the messages say), so the **orchestrator agent does it with
git**, not the `delegate` binary:
1. The orchestrator stages and commits in the worktree with `git -C <worktree>`, following the
   commit rules, as one or more incremental commits.
2. The orchestrator brings those commits onto the handoff's `target_branch` (cherry-pick or
   fast-forward merge).
3. `delegate close <id>` does the bookkeeping: it refuses if the worktree still has changes or
   the target branch doesn't contain the changes of the `agent/...` branch (merging the branch
   into the target would change something), otherwise it marks the handoff
   `done`, closes the tab, removes the worktree and deletes the `agent/...` branch.

Conflicts are not expected: the orchestrator splits work so that no two handoffs running in
parallel touch the same files. If one happens anyway, the orchestrator stops and asks the human.

### Dependent handoffs
A handoff with `depends_on` starts from the `target_branch` of the handoffs it depends on (once
they are `done`), not from `HEAD`. The orchestrator passes it with `delegate dispatch <id> --base <branch>`.

### Commit rules
Stored in `.delegate/commit-rules.md` and given to the orchestrator. Default (Mitchell style):
- Plain language, no jargon, no semicolons or em dashes
- Explain what was done and why
- Include benchmark results only if they were part of the handoff (never run new ones)
- Include references when useful
- No co-author lines, never push

## 4. Project layout created by `delegate init` (proposed)

```
<repo>/
├── .delegate/               # listed in .git/info/exclude, so it is never committed
│   ├── config.yaml          # multiplexer, diff command, models per agent
│   ├── commit-rules.md      # commit message rules for the orchestrator
│   ├── handoffs/            # T1-<slug>.md ...
│   └── reports/             # T1-<slug>.md ...
└── .opencode/               # committed, so every worktree has the same agents and prompts
    ├── opencode.jsonc       # { "default_agent": "orchestrator" }, excluded, main repo only
    ├── agents/              # generated agent definitions (orchestrator, worker, researcher)
    └── commands/            # generated reusable prompts (see section 6)

<repo>-wt/                   # sibling folder, holds all worker worktrees
├── opencode.jsonc           # { "default_agent": "worker" }
├── T1-<slug>/
└── T2-<slug>/
```

`.delegate/` is excluded through `.git/info/exclude` rather than `.gitignore`, so it never shows
up in commits. Workers get absolute paths to their handoff and report files, since those live in
the main repo, not in the worktree.

`.opencode/` **is committed**. A worktree only contains tracked files, so this is how workers get
the agent definitions. `init` tells the user to commit it.

The opencode v2 TUI has no `--agent` flag (only `opencode run` does), so the worker role is picked
through `default_agent` in `<repo>-wt/opencode.jsonc`. Verified on opencode v2.4.1: a session
started in `<repo>-wt/T1-x/` loads that file.

The orchestrator is picked the same way, but without touching tracked files: `init` writes
`<repo>/.opencode/opencode.jsonc` with `{ "default_agent": "orchestrator" }` and lists
`/.opencode/opencode.jsonc` in `.git/info/exclude`, so the rest of `.opencode/` stays committed
but this file never reaches a worktree. opencode loads it after `<repo>/opencode.json(c)`, so it
wins over a repo's own config, and `delegate start` runs plain `opencode`. `OPENCODE_CONFIG`
does not work for this: the TUI is a client of the shared background service, which resolves
config without seeing the TUI's environment (verified on v2.4.1).

A repo that commits a root `opencode.json(c)` setting `default_agent` breaks the worker side:
that file is in every worktree and wins over `<repo>-wt/opencode.jsonc`. `init` warns about it.

`dispatch` runs `opencode debug agents` in the worktree before `opencode --prompt`. Without that
warm-up the service can handle the prompt before `default_agent` is applied for the new
directory, and the worker starts as the Build agent (seen on v2.4.1).

Example `config.yaml`:

```yaml
diff_command: "hunk"               # or "lazygit", any command run in the worktree, "" for the built-in loop
agents:
  orchestrator: { model: <model id> }
  worker:       { model: <model id> }
  researcher:   { model: <model id> }
```

## 5. CLI commands

| Command | Used by | Description |
|---|---|---|
| `delegate init` | human | Runs `git init` if needed, creates `.delegate/` and `<repo>-wt/opencode.jsonc`, asks for the diff command and a model per agent (from `opencode models`), writes `.opencode/agents/` and the excluded `.opencode/opencode.jsonc` |
| `delegate start` | human | Starts the orchestrator. Inside tmux it reuses the current session (new window). Outside tmux it creates a session named after the repo and attaches |
| `delegate status` | both | Lists handoffs with status, and "report ready" when a report exists |
| `delegate show <id>` | both | Prints the handoff, its worktree path and its report if there is one |
| `delegate handoff create --title <t>` | orchestrator | Creates a handoff file with the next free T-number and prints its path |
| `delegate dispatch <id>... [--base <ref>]` | orchestrator | For each handoff: create worktree and branch, open a tab, start the worker with its prompt, open the diff viewer in a split to the right, set status `running` |
| `delegate close <id>` | orchestrator | After the orchestrator committed and landed the work: checks it is on the target branch, sets `done`, closes the tab, removes the worktree and branch |
| `delegate reject <id>` | orchestrator | Sets `rejected`, closes the tab, removes the worktree and branch |

`dispatch`, `close` and `reject` work on the tmux session the orchestrator runs in (found through
`$TMUX`, since the orchestrator's shell inherits it). Worker tabs open as new windows in that
session, so a user who already lives in tmux never gets a second session.

The human approves in the orchestrator chat, not with a CLI command. The orchestrator then
commits with git and calls `close`. This keeps the conversation as the single place where
decisions happen.

## 6. Prompt library (later)

Reusable prompts generated as opencode custom commands, so they can be run from any session.
Starting set:
- **simplify**: pass over the diff looking for ways to end up with less code: overly defensive
  checks, over-generalized helpers, one-off functions, low-value tests. Say so if there are none.
- **incremental-commits**: split work into a stack of commits that are each reviewable on their
  own; not too small, not one mega commit.
- **pr-review**: adversarial review for correctness, performance claims and missed improvements; produces a report.
- **bug-triage**: treat the reporter's claims skeptically and reproduce from first principles.

Users can add their own prompts to the same folder.

## 7. Architecture

- **Language:** Go
- **CLI framework:** cobra
- **Agent runtime:** opencode v2 or newer (older versions are not supported)
- **Config:** YAML

Keep it small:
- `Multiplexer` interface with only what the commands use: ensure session, open tab (name, dir,
  command), split right (dir, command), close tab. tmux is the only implementation.
- opencode is called directly (`opencode --prompt ...` in the tab, `opencode models` in `init`),
  no runtime interface.
- The diff viewer is just `diff_command` from the config, run in the right split. If it is empty
  or not installed, fall back to a `git status` / `git diff --stat` loop. `init` defaults to
  `lazygit` or `hunk` if installed, else the loop (`git diff` is not offered: it exits when
  you leave the pager, which closes the split).

## 8. Decisions made
- Approval happens in the orchestrator's opencode session, after the human reviews the worker's diff.
- opencode v2+ is the only supported agent runtime; config files, agents and commands follow its format.
- One git worktree per worker.
- The orchestrator commits approved work; workers never commit; nothing is pushed.
- One tab per worker, with the agent on the left and the diff viewer split to the right.
- Worktrees live in a sibling `<repo>-wt/` folder; `.delegate/` is excluded via `.git/info/exclude`.
- Only opencode v2 or newer is supported.
- `.opencode/` (agents and prompts) is committed so worktrees have it.
- The orchestrator agent writes and lands commits with git. The binary only does bookkeeping
  (`delegate close`). Rule of thumb: use agents for anything that needs judgment, the binary
  for state, worktrees and the multiplexer.
- Dependent handoffs start from their dependencies' target branch.
- Researcher notes and `delegate research` are deferred. Rex (Superlogical) is the likely second
  multiplexer, deferred until tmux works.
- MVP status is only `pending | running | done | rejected`, changed only by orchestrator
  commands. Workers just write their report file. No locking, no review or accepted states.
