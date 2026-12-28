// git-ctx: Dispatch coding agents and keep the handoff in git.
//
// A lead agent starts Gemini, Claude, Codex, or Cursor with git ctx dispatch.
// Progress, results, notes, tasks, and locks live in .git/context and are
// private to the clone. Shared storage that syncs with push/pull is not
// available yet.
//
// Usage:
//
//	git ctx dispatch gemini "Review the auth retry path"
//	git ctx job show job-abc12345
//	git ctx add "Why I chose JWT"
//	git ctx lock src/auth/
package main

import (
	"fmt"
	"os"

	"github.com/jxucoder/git-context/internal/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
