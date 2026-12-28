# git-context

Codex and Gemini can share one machine. You talk to Codex. When you want Gemini to do something, Codex asks Gemini, Gemini works, and the result comes back to Codex.

## One scenario

Your computer has Codex and Gemini installed.

You tell Codex:

```text
Gemini, review the auth retry path and report back.
```

Codex runs:

```bash
git ctx dispatch gemini "Review the auth retry path. Report the bug, the file, and the evidence."
```

What happens:

1. Codex writes the task down. Gemini cannot see the Codex chat, so the task has to be complete.
2. Gemini starts and does the review.
3. Gemini saves progress and the result in this git clone.
4. Codex reads the result, checks it, and tells you what Gemini found.

You stay in the Codex chat the whole time.

## Setup

Install `git-ctx`, then give Codex the skill:

```bash
make install

mkdir -p ~/.agents/skills/git-context
cp skill/SKILL.md ~/.agents/skills/git-context/SKILL.md
```

Gemini must already be installed and signed in. Check with:

```bash
git ctx agents
```

## The commands in that scenario

```bash
# Codex starts Gemini and waits for the result
git ctx dispatch gemini "Review the auth retry path. Report the bug, the file, and the evidence."

# See what Gemini reported
git ctx job show <id>
```

By default Gemini only reads. If you want Gemini to edit files, Codex adds `--write`.

## License

Apache License 2.0 — see [LICENSE](LICENSE)
