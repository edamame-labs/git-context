---
name: git-context
description: Dispatch a coding task to Gemini, Claude, Codex, or Cursor and record progress and the result in git. Use when the user names another agent, asks to hand work off, or wants a second agent to do something and report back.
---

# git-context

You are the lead agent. When the user names another agent, dispatch that agent with `git ctx`. Do not ask the user to paste a Markdown handoff into another chat.

The worker cannot see this conversation. The prompt you pass must stand alone.

Jobs, progress, and results live in `.git/context` and are visible from every worktree of this clone. `git ctx push` and `git ctx pull` are not available yet.

## Dispatch

```bash
# See which worker CLIs are installed
git ctx agents

# Read-only by default. Waits until the worker finishes and prints the result.
git ctx dispatch gemini "Review the auth retry path. Report the bug, the file, and the evidence."

# Allow edits only when the user asked that agent to change code
git ctx dispatch claude --write "Add the missing null check in src/auth.go and run the auth tests."

# Long jobs: start, keep working, then collect the result
git ctx dispatch cursor --detach "Summarize the failing tests and the likely cause"
git ctx job show job-abc12345
git ctx job wait job-abc12345
```

Agent names: `gemini` (falls back to `agy`), `claude`, `codex`, `cursor`.

## When the user names an agent

1. Check the CLI is available with `git ctx agents`. If it is missing, say so and stop.
2. Write a self-contained prompt: goal, files in scope, files to leave alone, and what the result must contain.
3. Run `git ctx dispatch <agent> "<prompt>"`. Add `--write` only if the user asked that agent to edit files.
4. Read the printed result. For a detached job, poll with `git ctx job show <id>` or block with `git ctx job wait <id>`.
5. Verify the result yourself. Read the diff when the worker was allowed to write, and rerun the relevant check.
6. Tell the user what the worker found, where you agree, and what you checked.

Treat the worker result as a report to review. The lead agent remains responsible for the answer.

## Progress

The worker is instructed to report with:

```bash
git ctx job report <id> "what changed or what was found"
git ctx job result <id> -m "short result"
```

`git ctx job show <id>` prints status, progress, and the result. `git ctx job list` shows every job in this clone.

## Locks

If the worker may edit a path another agent could touch, lock it first:

```bash
git ctx lock src/auth/
git ctx dispatch claude --write "..."
git ctx unlock src/auth/
```

## Notes

Use memory entries for decisions that should survive this job:

```bash
git ctx add --title "Why the retry stays read-only" -m "..."
git ctx list
git ctx show <id>
```

Non-interactive sessions must pass `-m` or pipe content on stdin.

## Do not

- Dispatch without a self-contained prompt
- Pass `--write` for a review or a question
- Accept a worker result without checking it
- Commit or push because the worker suggested it
