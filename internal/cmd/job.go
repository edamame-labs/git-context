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
	"github.com/jxucoder/git-context/internal/storage"
	"github.com/spf13/cobra"
)

var (
	jobResultMessage string
	jobWaitTimeout   time.Duration
	jobRunTimeout    time.Duration
)

var jobCmd = &cobra.Command{
	Use:   "job",
	Short: "Inspect and report on dispatched jobs",
}

var jobListCmd = &cobra.Command{
	Use:   "list",
	Short: "List dispatched jobs, newest first",
	RunE:  runJobList,
}

var jobShowCmd = &cobra.Command{
	Use:   "show <id>",
	Short: "Show a job, its progress, and its result",
	Args:  cobra.ExactArgs(1),
	RunE:  runJobShow,
}

var jobWaitCmd = &cobra.Command{
	Use:   "wait <id>",
	Short: "Wait until a job finishes",
	Args:  cobra.ExactArgs(1),
	RunE:  runJobWait,
}

var jobReportCmd = &cobra.Command{
	Use:   "report <id> <message>",
	Short: "Record worker progress on a job",
	Args:  cobra.MinimumNArgs(2),
	RunE:  runJobReport,
}

var jobResultCmd = &cobra.Command{
	Use:   "result <id>",
	Short: "Record the worker result",
	Args:  cobra.ExactArgs(1),
	RunE:  runJobResult,
}

var jobCancelCmd = &cobra.Command{
	Use:   "cancel <id>",
	Short: "Stop a queued or running job",
	Args:  cobra.ExactArgs(1),
	RunE:  runJobCancel,
}

var jobRunCmd = &cobra.Command{
	Use:    "run <id>",
	Short:  "Run a queued job",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE:   runJobRun,
}

func init() {
	jobCmd.AddCommand(jobListCmd, jobShowCmd, jobWaitCmd, jobReportCmd, jobResultCmd, jobCancelCmd, jobRunCmd)
	jobResultCmd.Flags().StringVarP(&jobResultMessage, "message", "m", "", "Result text")
	jobWaitCmd.Flags().DurationVar(&jobWaitTimeout, "timeout", 0, "Give up after this duration (0 waits until the job finishes)")
	jobRunCmd.Flags().DurationVar(&jobRunTimeout, "timeout", dispatch.DefaultTimeout, "Maximum worker runtime (0 means no limit)")
}

func runJobList(cmd *cobra.Command, args []string) error {
	jobs, err := store.Local.ListJobs()
	if err := warnSkipped(err); err != nil {
		return err
	}
	sortJobs(jobs)
	if flagJSON {
		return printJSON(jobs)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tAGENT\tSTATUS\tMODE\tPROMPT")
	fmt.Fprintln(w, "----\t-----\t------\t----\t------")
	for _, job := range jobs {
		fmt.Fprintf(w, "%s\t%s\t[%s]\t%s\t%s\n", job.ID, job.Agent, job.Status, job.Mode, truncate(job.Prompt, 40))
	}
	return w.Flush()
}

func runJobShow(cmd *cobra.Command, args []string) error {
	job, err := dispatch.Refresh(store.Local, args[0])
	if err != nil {
		return jobError(args[0], err)
	}
	result, err := store.Local.ReadJobFile(job.ID, "result.md")
	if err != nil {
		return err
	}
	logText, err := store.Local.ReadJobFile(job.ID, "log.txt")
	if err != nil {
		return err
	}
	if flagJSON {
		return printJSON(map[string]any{
			"job":    job,
			"result": result,
			"log":    logText,
		})
	}
	fmt.Printf("%s\n", job.ID)
	fmt.Printf("agent: %s\nstatus: %s\nmode: %s\ntask: %s\n", job.Agent, job.Status, job.Mode, job.TaskID)
	fmt.Printf("prompt: %s\n", job.Prompt)
	if job.Error != "" {
		fmt.Printf("error: %s\n", job.Error)
	}
	if job.ReadOnlyViolation {
		fmt.Println("warning: read-only run changed the working tree")
	}
	if strings.TrimSpace(logText) != "" {
		fmt.Println("\nprogress:")
		fmt.Print(logText)
	}
	if strings.TrimSpace(result) != "" {
		fmt.Println("\nresult:")
		fmt.Print(result)
	}
	return nil
}

func runJobWait(cmd *cobra.Command, args []string) error {
	job, err := dispatch.Wait(store.Local, args[0], jobWaitTimeout)
	if err != nil && job == nil {
		return jobError(args[0], err)
	}
	if printErr := printJob(job, false); printErr != nil {
		return printErr
	}
	if job.Status != model.JobDone {
		if job.Error != "" {
			return fmt.Errorf("%s", job.Error)
		}
		return fmt.Errorf("job %s %s", job.ID, job.Status)
	}
	return err
}

func runJobReport(cmd *cobra.Command, args []string) error {
	message := strings.Join(args[1:], " ")
	if err := dispatch.Report(store.Local, args[0], message); err != nil {
		return jobError(args[0], err)
	}
	fmt.Printf("Reported: %s\n", args[0])
	return nil
}

func runJobResult(cmd *cobra.Command, args []string) error {
	result := jobResultMessage
	if result == "" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		result = string(data)
	}
	if err := dispatch.SaveResult(store.Local, args[0], result); err != nil {
		return jobError(args[0], err)
	}
	fmt.Printf("Result saved: %s\n", args[0])
	return nil
}

func runJobCancel(cmd *cobra.Command, args []string) error {
	if err := dispatch.Cancel(store.Local, args[0]); err != nil {
		return jobError(args[0], err)
	}
	fmt.Printf("Canceled: %s\n", args[0])
	return nil
}

func runJobRun(cmd *cobra.Command, args []string) error {
	gitCtx, err := os.Executable()
	if err != nil {
		return err
	}
	return dispatch.Run(store.Local, args[0], gitCtx, jobRunTimeout, os.Stderr)
}

func jobError(id string, err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), storage.ErrNotFound.Error()) {
		return fmt.Errorf("job not found: %s", id)
	}
	return err
}

func sortJobs(jobs []*model.Job) {
	for i := 0; i < len(jobs); i++ {
		for j := i + 1; j < len(jobs); j++ {
			if jobs[j].CreatedAt.After(jobs[i].CreatedAt) {
				jobs[i], jobs[j] = jobs[j], jobs[i]
			}
		}
	}
}
