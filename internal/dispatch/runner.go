package dispatch

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jxucoder/git-context/internal/model"
	"github.com/jxucoder/git-context/internal/storage"
)

// DefaultTimeout bounds a worker run when the caller does not pass one.
const DefaultTimeout = 45 * time.Minute

// Request starts one dispatch.
type Request struct {
	Store   *storage.LocalStorage
	Agent   string
	Prompt  string
	Write   bool
	WorkDir string
	// RunnerDir is the directory the detached runner starts in, so it opens
	// the same store that recorded the job. Empty means the current directory.
	RunnerDir string
	Timeout   time.Duration
	Detach    bool
	GitCtx    string
	Stdout    io.Writer
	Stderr    io.Writer
}

// Start records the job and either runs the worker or launches a detached runner.
func Start(req Request) (*model.Job, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, fmt.Errorf("dispatch prompt is empty")
	}
	agent, binary, err := Resolve(req.Agent)
	if err != nil {
		return nil, err
	}
	workDir, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return nil, err
	}
	if req.GitCtx == "" {
		req.GitCtx, err = os.Executable()
		if err != nil {
			return nil, err
		}
	}
	if req.Timeout < 0 {
		return nil, fmt.Errorf("timeout must be zero or positive")
	}
	if req.Stdout == nil {
		req.Stdout = os.Stdout
	}
	if req.Stderr == nil {
		req.Stderr = os.Stderr
	}

	mode := model.JobRead
	if req.Write {
		mode = model.JobWrite
	}
	job := model.NewJob(agent.Name, strings.TrimSpace(req.Prompt), workDir, model.GetAuthorShort(), mode)
	job.Binary = binary

	title := fmt.Sprintf("%s: %s", agent.Name, truncate(job.Prompt, 60))
	task := model.NewTask(title, job.Prompt, job.CreatedBy, false)
	if err := req.Store.WriteTask(task); err != nil {
		return nil, err
	}
	job.TaskID = task.ID

	if err := req.Store.WriteJob(job); err != nil {
		return nil, err
	}
	dir, err := req.Store.JobDir(job.ID)
	if err != nil {
		return nil, err
	}
	briefPath := filepath.Join(dir, "brief.md")
	if err := req.Store.WriteJobFile(job.ID, "brief.md", Brief(job, req.GitCtx, briefPath)); err != nil {
		return nil, err
	}

	if req.Detach {
		runnerDir := req.RunnerDir
		if runnerDir == "" {
			runnerDir, err = os.Getwd()
			if err != nil {
				return nil, err
			}
		}
		pid, err := launchDetached(req.GitCtx, job.ID, runnerDir, req.Timeout)
		if err != nil {
			_ = finish(req.Store, job.ID, model.JobFailed, nil, err.Error())
			return nil, err
		}
		_ = req.Store.UpdateJob(job.ID, func(j *model.Job) error {
			j.RunnerPID = pid
			return nil
		})
		return req.Store.ReadJob(job.ID)
	}
	if err := Run(req.Store, job.ID, req.GitCtx, req.Timeout, req.Stderr); err != nil {
		updated, readErr := req.Store.ReadJob(job.ID)
		if readErr != nil {
			return nil, err
		}
		return updated, err
	}
	return req.Store.ReadJob(job.ID)
}

func launchDetached(gitCtx, jobID, runnerDir string, timeout time.Duration) (int, error) {
	cmd := exec.Command(gitCtx, "job", "run", jobID, "--timeout", timeout.String())
	cmd.Dir = runnerDir
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	return pid, cmd.Process.Release()
}

// Run executes the worker for a queued job and records the outcome.
func Run(store *storage.LocalStorage, jobID, gitCtx string, timeout time.Duration, stderr io.Writer) error {
	if timeout < 0 {
		return fmt.Errorf("timeout must be zero or positive")
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if gitCtx == "" {
		var err error
		gitCtx, err = os.Executable()
		if err != nil {
			return err
		}
	}

	job, err := store.ReadJob(jobID)
	if err != nil {
		return err
	}
	if job.Terminal() {
		return fmt.Errorf("job %s is already %s", job.ID, job.Status)
	}

	before, _ := gitStatus(job.WorkDir)
	now := time.Now().UTC()
	if err := store.UpdateJob(job.ID, func(j *model.Job) error {
		if j.Status == model.JobCanceled {
			return fmt.Errorf("job %s was canceled", j.ID)
		}
		j.Status = model.JobRunning
		j.StartedAt = &now
		j.RunnerPID = os.Getpid()
		return nil
	}); err != nil {
		return err
	}
	_ = store.UpdateTask(job.TaskID, func(t *model.Task) error {
		return t.Claim(job.Agent)
	})
	_ = store.AppendJobLog(job.ID, fmt.Sprintf("%s started %s", now.Format(time.RFC3339), job.Agent))

	dir, err := store.JobDir(job.ID)
	if err != nil {
		return err
	}
	briefPath := filepath.Join(dir, "brief.md")
	instruction := Instruction(job.ID, briefPath)
	argv := Command(job.Binary, job.Mode, job.WorkDir, instruction)
	if len(argv) == 0 {
		return finish(store, job.ID, model.JobFailed, nil, "empty worker command")
	}

	ctx := context.Background()
	cancel := func() {}
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
	}
	defer cancel()

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = job.WorkDir
	cmd.Env = append(os.Environ(),
		"GIT_CTX_JOB="+job.ID,
		"GIT_CTX_MODE="+string(job.Mode),
		"PATH="+filepath.Dir(gitCtx)+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	isolate(cmd)
	// CommandContext kills only the worker. Kill the process group so a child
	// that inherited the pipes cannot keep Wait blocked after the timeout.
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return killPID(cmd.Process.Pid)
	}
	cmd.WaitDelay = 3 * time.Second

	var output lockedBuffer
	logFile, err := os.OpenFile(filepath.Join(dir, "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	defer logFile.Close()
	// One writer for both streams. os/exec copies stdout and stderr in
	// separate goroutines, and bytes.Buffer is not safe for concurrent writes.
	combined := io.MultiWriter(&output, logFile, stderr)
	cmd.Stdout = combined
	cmd.Stderr = combined

	if err := cmd.Start(); err != nil {
		return finish(store, job.ID, model.JobFailed, nil, err.Error())
	}
	_ = store.UpdateJob(job.ID, func(j *model.Job) error {
		j.PID = cmd.Process.Pid
		return nil
	})

	waitErr := cmd.Wait()
	exitCode := 0
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}

	current, readErr := store.ReadJob(job.ID)
	if readErr == nil && current.Status == model.JobCanceled {
		return nil
	}

	result, _ := store.ReadJobFile(job.ID, "result.md")
	if strings.TrimSpace(result) == "" && strings.TrimSpace(output.String()) != "" {
		result = strings.TrimSpace(output.String())
		_ = store.WriteJobFile(job.ID, "result.md", result+"\n")
	}

	if job.Mode == model.JobRead {
		after, _ := gitStatus(job.WorkDir)
		if after != before {
			_ = store.UpdateJob(job.ID, func(j *model.Job) error {
				j.ReadOnlyViolation = true
				return nil
			})
			_ = store.AppendJobLog(job.ID, "read-only run changed the working tree")
		}
	}

	if ctx.Err() == context.DeadlineExceeded {
		if cmd.Process != nil {
			_ = killPID(cmd.Process.Pid)
		}
		return finish(store, job.ID, model.JobFailed, &exitCode, "timed out")
	}
	if waitErr != nil {
		msg := waitErr.Error()
		if strings.TrimSpace(result) == "" {
			msg = strings.TrimSpace(msg + "\n" + output.String())
		}
		return finish(store, job.ID, model.JobFailed, &exitCode, msg)
	}
	if strings.TrimSpace(result) == "" {
		return finish(store, job.ID, model.JobFailed, &exitCode, "worker exited without a result")
	}
	return finish(store, job.ID, model.JobDone, &exitCode, "")
}

// Report appends a progress note to the job and its task.
func Report(store *storage.LocalStorage, jobID, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		return fmt.Errorf("progress message is empty")
	}
	job, err := store.ReadJob(jobID)
	if err != nil {
		return err
	}
	if job.Terminal() {
		return fmt.Errorf("job %s is already %s", job.ID, job.Status)
	}
	line := fmt.Sprintf("%s %s", time.Now().UTC().Format(time.RFC3339), message)
	if err := store.AppendJobLog(job.ID, line); err != nil {
		return err
	}
	return store.UpdateTask(job.TaskID, func(t *model.Task) error {
		t.AddComment(job.Agent, message)
		return nil
	})
}

// SaveResult stores the worker's result text. The runner marks the job done
// when the process exits.
func SaveResult(store *storage.LocalStorage, jobID, result string) error {
	result = strings.TrimSpace(result)
	if result == "" {
		return fmt.Errorf("result is empty")
	}
	job, err := store.ReadJob(jobID)
	if err != nil {
		return err
	}
	if job.Status == model.JobCanceled {
		return fmt.Errorf("job %s was canceled", job.ID)
	}
	if err := store.WriteJobFile(job.ID, "result.md", result+"\n"); err != nil {
		return err
	}
	return store.UpdateTask(job.TaskID, func(t *model.Task) error {
		t.AddComment(job.Agent, "result: "+truncate(result, 200))
		return nil
	})
}

// Cancel stops a queued or running job.
func Cancel(store *storage.LocalStorage, jobID string) error {
	job, err := store.ReadJob(jobID)
	if err != nil {
		return err
	}
	if job.Terminal() {
		return fmt.Errorf("job %s is already %s", job.ID, job.Status)
	}
	if err := store.UpdateJob(job.ID, func(j *model.Job) error {
		if j.Terminal() {
			return fmt.Errorf("job %s is already %s", j.ID, j.Status)
		}
		now := time.Now().UTC()
		j.Status = model.JobCanceled
		j.FinishedAt = &now
		j.Error = "canceled"
		return nil
	}); err != nil {
		return err
	}
	_ = killPID(job.PID)
	_ = killPID(job.RunnerPID)
	_ = store.AppendJobLog(job.ID, "canceled")
	return nil
}

// Wait polls until the job reaches a terminal state or the timeout expires.
func Wait(store *storage.LocalStorage, jobID string, timeout time.Duration) (*model.Job, error) {
	deadline := time.Time{}
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	for {
		job, err := Refresh(store, jobID)
		if err != nil {
			return nil, err
		}
		if job.Terminal() {
			return job, nil
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return job, fmt.Errorf("timed out waiting for %s", jobID)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Refresh marks a running job failed when its runner process is gone.
func Refresh(store *storage.LocalStorage, jobID string) (*model.Job, error) {
	job, err := store.ReadJob(jobID)
	if err != nil {
		return nil, err
	}
	if job.Status != model.JobRunning && job.Status != model.JobQueued {
		return job, nil
	}
	pid := job.RunnerPID
	if pid == 0 {
		pid = job.PID
	}
	if pid == 0 || pidAlive(pid) {
		return job, nil
	}
	// Give the runner a moment to write the terminal state.
	time.Sleep(300 * time.Millisecond)
	job, err = store.ReadJob(jobID)
	if err != nil {
		return nil, err
	}
	if job.Terminal() {
		return job, nil
	}
	_ = finish(store, job.ID, model.JobFailed, nil, "worker process exited without recording a result")
	return store.ReadJob(job.ID)
}

func finish(store *storage.LocalStorage, jobID string, status model.JobStatus, exitCode *int, errMsg string) error {
	err := store.UpdateJob(jobID, func(j *model.Job) error {
		if j.Status == model.JobCanceled {
			return nil
		}
		now := time.Now().UTC()
		j.Status = status
		j.FinishedAt = &now
		j.ExitCode = exitCode
		j.Error = errMsg
		j.PID = 0
		return nil
	})
	if err != nil {
		return err
	}
	job, readErr := store.ReadJob(jobID)
	if readErr != nil {
		return readErr
	}
	if job.Status == model.JobCanceled {
		return nil
	}
	_ = store.UpdateTask(job.TaskID, func(t *model.Task) error {
		if status == model.JobDone {
			t.Done()
			return nil
		}
		if errMsg != "" {
			t.AddComment(job.Agent, "failed: "+truncate(errMsg, 200))
		}
		return nil
	})
	if status == model.JobDone {
		_ = store.AppendJobLog(jobID, "done")
		return nil
	}
	_ = store.AppendJobLog(jobID, "failed: "+errMsg)
	if errMsg != "" {
		return fmt.Errorf("%s", errMsg)
	}
	return fmt.Errorf("job %s failed", jobID)
}

func gitStatus(dir string) (string, error) {
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}

// lockedBuffer is a bytes buffer safe for concurrent stdout and stderr copies.
type lockedBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func truncate(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-3]) + "..."
}
