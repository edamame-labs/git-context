package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jxucoder/git-context/internal/dispatch"
	"github.com/jxucoder/git-context/internal/model"
	"github.com/spf13/cobra"
)

var (
	dispatchWrite   bool
	dispatchDetach  bool
	dispatchTimeout time.Duration
	dispatchDir     string
	dispatchMessage string
)

var agentsCmd = &cobra.Command{
	Use:   "agents",
	Short: "List worker CLIs this machine can dispatch to",
	RunE:  runAgents,
}

var dispatchCmd = &cobra.Command{
	Use:   "dispatch <agent> [prompt]",
	Short: "Hand a task to Gemini, Claude, Codex, or Cursor",
	Long: `Dispatch starts a worker CLI, records the job in .git/context, and returns the result.

The worker cannot see this chat. The prompt must be self-contained. By default
the worker is read-only and the command waits until the worker finishes.
Pass --write when the worker should edit files, and --detach to return as soon
as the job is recorded.

Examples:
  git ctx dispatch gemini "Review the auth retry path and report the bug"
  git ctx dispatch claude --write "Add the missing null check in src/auth.go"
  git ctx dispatch cursor --detach "Summarize failing tests"
  echo "Review the diff" | git ctx dispatch codex`,
	Args: cobra.MinimumNArgs(1),
	RunE: runDispatch,
}

func init() {
	dispatchCmd.Flags().BoolVar(&dispatchWrite, "write", false, "Allow the worker to edit files")
	dispatchCmd.Flags().BoolVar(&dispatchDetach, "detach", false, "Start the worker and return immediately")
	dispatchCmd.Flags().DurationVar(&dispatchTimeout, "timeout", dispatch.DefaultTimeout, "Maximum worker runtime (0 means no limit)")
	dispatchCmd.Flags().StringVar(&dispatchDir, "dir", "", "Working directory for the worker (default: current directory)")
	dispatchCmd.Flags().StringVarP(&dispatchMessage, "message", "m", "", "Prompt text")
}

func runAgents(cmd *cobra.Command, args []string) error {
	agents := dispatch.Detect()
	if flagJSON {
		return printJSON(agents)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "AGENT\tSTATUS\tBINARY")
	fmt.Fprintln(w, "-----\t------\t------")
	for _, agent := range agents {
		status := "missing"
		binary := strings.Join(agent.Binaries, ", ")
		if agent.Found != "" {
			status = "ready"
			binary = agent.Found
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", agent.Name, status, binary)
	}
	return w.Flush()
}

func runDispatch(cmd *cobra.Command, args []string) error {
	agent := args[0]
	prompt, err := dispatchPrompt(args[1:])
	if err != nil {
		return err
	}
	workDir := dispatchDir
	if workDir == "" {
		workDir, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	gitCtx, err := os.Executable()
	if err != nil {
		return err
	}

	timeout := dispatchTimeout
	job, err := dispatch.Start(dispatch.Request{
		Store:   store.Local,
		Agent:   agent,
		Prompt:  prompt,
		Write:   dispatchWrite,
		WorkDir: workDir,
		Timeout: timeout,
		Detach:  dispatchDetach,
		GitCtx:  gitCtx,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
	})
	if job == nil {
		return err
	}
	if printErr := printJob(job, dispatchDetach || err != nil); printErr != nil {
		return printErr
	}
	return err
}

func dispatchPrompt(args []string) (string, error) {
	if dispatchMessage != "" {
		return dispatchMessage, nil
	}
	if len(args) > 0 {
		return strings.Join(args, " "), nil
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", err
	}
	prompt := strings.TrimSpace(string(data))
	if prompt == "" {
		return "", fmt.Errorf("dispatch prompt is empty")
	}
	return prompt, nil
}

func printJob(job *model.Job, summaryOnly bool) error {
	if flagJSON {
		return printJSON(job)
	}
	fmt.Printf("%s  %s  [%s]  %s\n", job.ID, job.Agent, job.Status, job.Mode)
	if job.TaskID != "" {
		fmt.Printf("task %s\n", job.TaskID)
	}
	if summaryOnly || job.Status != model.JobDone {
		if job.Error != "" {
			fmt.Printf("error: %s\n", job.Error)
		}
		if job.ReadOnlyViolation {
			fmt.Println("warning: read-only run changed the working tree")
		}
		return nil
	}
	result, err := store.Local.ReadJobFile(job.ID, "result.md")
	if err != nil {
		return err
	}
	if strings.TrimSpace(result) != "" {
		fmt.Println()
		fmt.Print(result)
		if !strings.HasSuffix(result, "\n") {
			fmt.Println()
		}
	}
	return nil
}
