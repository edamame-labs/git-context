package dispatch

import (
	"fmt"
	"strings"

	"github.com/jxucoder/git-context/internal/model"
)

// Brief is the self-contained task the worker reads. The worker cannot see
// the lead agent's chat, so the brief carries the goal, the mode, and the
// commands used to report progress and the result.
func Brief(job *model.Job, gitCtx, briefPath string) string {
	modeRule := "Read-only. Do not modify files."
	if job.Mode == model.JobWrite {
		modeRule = "Write mode. Edit only what the goal requires."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Dispatch %s\n\n", job.ID)
	fmt.Fprintf(&b, "You are a worker agent. The lead agent cannot see your chat, and you cannot see theirs.\n\n")
	fmt.Fprintf(&b, "## Goal\n\n%s\n\n", strings.TrimSpace(job.Prompt))
	fmt.Fprintf(&b, "## Rules\n\n")
	fmt.Fprintf(&b, "- %s\n", modeRule)
	fmt.Fprintf(&b, "- Work in %s.\n", job.WorkDir)
	fmt.Fprintf(&b, "- Do not commit, push, change git config, or print secrets.\n")
	fmt.Fprintf(&b, "- Report progress as you go:\n\n")
	fmt.Fprintf(&b, "```bash\n%s job report %s \"what you just learned or finished\"\n```\n\n", gitCtx, job.ID)
	fmt.Fprintf(&b, "- When the goal is done, record the result. Keep it short: what you did, what you found, and any file you changed.\n\n")
	fmt.Fprintf(&b, "```bash\n%s job result %s -m \"your result\"\n```\n\n", gitCtx, job.ID)
	fmt.Fprintf(&b, "- Then exit. The lead agent reviews your result and any diff.\n")
	fmt.Fprintf(&b, "\nBrief file: %s\n", briefPath)
	return b.String()
}

// Instruction is the short prompt passed to the worker CLI.
func Instruction(jobID, briefPath string) string {
	return fmt.Sprintf("You are the worker for git-context job %s. Read the brief at %s and follow it exactly, including the progress and result commands.", jobID, briefPath)
}
