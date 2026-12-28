# git-context

**Hand a coding task to another agent, and keep the handoff in git.**

You talk to a lead agent. When you say "Gemini, review this" or "Claude, add the missing test", the lead runs `git ctx dispatch`. git-context starts that agent's CLI, records progress, and stores the result in `.git/context`. The lead reads the result, checks the diff, and reports back to you.

The same store still holds notes, tasks, and locks. Everything is private to the clone and shared by every worktree of that clone.

## How a dispatch works

1. The lead agent writes a self-contained prompt. The worker cannot see the lead's chat.
2. `git ctx dispatch` starts the worker CLI: Gemini, Claude, Codex, or Cursor.
3. The worker reports progress with `git ctx job report` and saves the result with `git ctx job result`.
4. The lead reads `git ctx job show`, verifies the result, and answers you.

Read-only is the default. Pass `--write` only when the worker should edit files. The worker is told not to commit or push.

```bash
# Which worker CLIs are installed and signed in on this machine
git ctx agents

# Wait for the worker and print the result
git ctx dispatch gemini "Review the auth retry path and report the bug"

# Let the worker edit files
git ctx dispatch claude --write "Add the missing null check in src/auth.go"

# Start the worker and collect the result later
git ctx dispatch cursor --detach "Summarize the failing tests"
git ctx job list
git ctx job show job-abc12345
git ctx job wait job-abc12345
```

## Install the skill

The skill tells the lead agent to dispatch when you name another agent.

```bash
# Codex
mkdir -p ~/.agents/skills/git-context
cp skill/SKILL.md ~/.agents/skills/git-context/SKILL.md

# Claude Code
mkdir -p ~/.claude/skills/git-context
cp skill/SKILL.md ~/.claude/skills/git-context/SKILL.md

# Cursor
mkdir -p ~/.cursor/skills/git-context
cp skill/SKILL.md ~/.cursor/skills/git-context/SKILL.md
```

Then, in the lead agent, say: `Gemini, review the auth retry path and report back.`

## Installation

Dispatch is in this source tree. Build it with Go 1.21 or newer:

```bash
make install
```

That installs `git-ctx` to `~/.local/bin` and adds the `git ctx` alias.

Published release binaries on GitHub are the previous context-storage builds. Use `make install` or `go install` from this revision when you need `dispatch`.

```bash
go install github.com/jxucoder/git-context/cmd/git-ctx@latest
git config --global alias.ctx '!git-ctx'
```

`@latest` follows the module path. Until a release includes dispatch, build from source.

Worker CLIs must already be installed and signed in:

| Agent | Command looked up |
|-------|-------------------|
| `gemini` | `gemini`, then `agy` |
| `claude` | `claude` |
| `codex` | `codex` |
| `cursor` | `cursor-agent`, then `agent` |

## Commands

### Dispatch

| Command | Description |
|---------|-------------|
| `git ctx agents` | List worker CLIs and whether each one is installed |
| `git ctx dispatch <agent> <prompt>` | Start a worker and wait for the result |
| `git ctx dispatch <agent> --write <prompt>` | Allow the worker to edit files |
| `git ctx dispatch <agent> --detach <prompt>` | Start the worker and return immediately |
| `git ctx job list` | List jobs, newest first |
| `git ctx job show <id>` | Show status, progress, and result |
| `git ctx job wait <id>` | Wait until the job finishes |
| `git ctx job report <id> <message>` | Record worker progress |
| `git ctx job result <id> -m <text>` | Record the worker result |
| `git ctx job cancel <id>` | Stop a queued or running job |

`--timeout` defaults to 45 minutes. `--timeout 0` means no limit. `--dir` sets the worker's working directory. `--json` prints machine-readable output for `agents`, `dispatch`, `job list`, and `job show`.

A read-only job that changes the working tree is still recorded, and `job show` reports the change.

### Memory

| Command | Description |
|---------|-------------|
| `git ctx add [--title "T"] [-m "content"]` | Add a note |
| `git ctx list` | List notes, newest first |
| `git ctx show <id>` | View a note |
| `git ctx edit <id>` | Edit a note |
| `git ctx rm <id>` | Remove a note |
| `git ctx search "query"` | Search notes |

### Tasks and locks

| Command | Description |
|---------|-------------|
| `git ctx task add "title" [-d "description"]` | Create a task |
| `git ctx task list` | List tasks |
| `git ctx task show <id>` | View a task |
| `git ctx task claim <id>` | Take ownership |
| `git ctx task drop <id>` | Release ownership |
| `git ctx task done <id>` | Mark complete |
| `git ctx task comment <id> "msg"` | Add a comment |
| `git ctx lock <target>` | Lock a path or task |
| `git ctx lock list` | List active locks |
| `git ctx unlock [target]` | Release a lock, or all of your locks |

Locks expire after 4 hours. Dispatch creates a task for each job and marks that task done when the worker succeeds.

### Sync (planned)

| Command | Description |
|---------|-------------|
| `git ctx push` | Not available yet |
| `git ctx pull` | Not available yet |

`--shared` exits with an error until shared storage exists.

## Storage

```
.git/context/
├── jobs/       dispatched worker runs, briefs, logs, and results
├── memory/     notes
├── tasks/      tasks and comments
└── locks/      path and task locks
```

## License

Apache License 2.0 — see [LICENSE](LICENSE)
