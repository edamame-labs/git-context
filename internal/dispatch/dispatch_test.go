package dispatch

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jxucoder/git-context/internal/model"
	"github.com/jxucoder/git-context/internal/storage"
)

func TestLookupAliases(t *testing.T) {
	agent, err := Lookup("agy")
	if err != nil || agent.Name != "gemini" {
		t.Fatalf("agy: got %+v, %v", agent, err)
	}
	if _, err := Lookup("nope"); err == nil {
		t.Fatal("expected unknown agent error")
	}
}

func TestDispatchWaitReportsAndReturnsResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker is a shell script")
	}
	repo, store, bin := setupDispatch(t)
	t.Setenv("GIT_CTX_WORKER", writeWorker(t, `
echo "worker starting"
"$GIT_CTX_BIN" job report "$GIT_CTX_JOB" "looked at the retry path"
"$GIT_CTX_BIN" job result "$GIT_CTX_JOB" -m "missing null check in retry"
`))

	job, err := Start(Request{
		Store:   store,
		Agent:   "gemini",
		Prompt:  "Review the auth retry path",
		WorkDir: repo,
		Timeout: 20 * time.Second,
		GitCtx:  bin,
		Stderr:  os.Stderr,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if job.Status != model.JobDone {
		t.Fatalf("status = %s, error = %s", job.Status, job.Error)
	}
	result, err := store.ReadJobFile(job.ID, "result.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "missing null check") {
		t.Fatalf("result = %q", result)
	}
	task, err := store.ReadTask(job.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != model.TaskDone {
		t.Fatalf("task status = %s", task.Status)
	}
	if len(task.Comments) == 0 {
		t.Fatal("expected progress comments")
	}
}

func TestDispatchDetachAndWait(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker is a shell script")
	}
	repo, store, bin := setupDispatch(t)
	t.Setenv("GIT_CTX_WORKER", writeWorker(t, `
sleep 0.2
"$GIT_CTX_BIN" job result "$GIT_CTX_JOB" -m "detached result"
`))

	job, err := Start(Request{
		Store:     store,
		Agent:     "claude",
		Prompt:    "Summarize the failing test",
		WorkDir:   repo,
		RunnerDir: repo,
		Timeout:   20 * time.Second,
		Detach:    true,
		GitCtx:    bin,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	done, err := Wait(store, job.ID, 20*time.Second)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if done.Status != model.JobDone {
		logText, _ := store.ReadJobFile(job.ID, "log.txt")
		t.Fatalf("status = %s error = %s log = %s", done.Status, done.Error, logText)
	}
	result, _ := store.ReadJobFile(job.ID, "result.md")
	if !strings.Contains(result, "detached result") {
		t.Fatalf("result = %q", result)
	}
}

func TestDispatchReadOnlyViolation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker is a shell script")
	}
	repo, store, bin := setupDispatch(t)
	t.Setenv("GIT_CTX_WORKER", writeWorker(t, `
echo changed > touched.txt
"$GIT_CTX_BIN" job result "$GIT_CTX_JOB" -m "changed a file"
`))

	job, err := Start(Request{
		Store:   store,
		Agent:   "codex",
		Prompt:  "Review only",
		WorkDir: repo,
		Timeout: 20 * time.Second,
		GitCtx:  bin,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !job.ReadOnlyViolation {
		t.Fatal("expected read-only violation")
	}
}

func TestDispatchConcurrentOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker is a shell script")
	}
	repo, store, bin := setupDispatch(t)
	t.Setenv("GIT_CTX_WORKER", writeWorker(t, `
i=0
while [ "$i" -lt 200 ]; do
  echo "stdout $i"
  echo "stderr $i" >&2
  i=$((i + 1))
done
"$GIT_CTX_BIN" job result "$GIT_CTX_JOB" -m "captured both streams"
`))

	job, err := Start(Request{
		Store:   store,
		Agent:   "gemini",
		Prompt:  "Write to both streams",
		WorkDir: repo,
		Timeout: 20 * time.Second,
		GitCtx:  bin,
		Stderr:  io.Discard,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if job.Status != model.JobDone {
		t.Fatalf("status = %s error = %s", job.Status, job.Error)
	}
}

func TestDispatchTimeoutKillsChildProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker is a shell script")
	}
	repo, store, bin := setupDispatch(t)
	t.Setenv("GIT_CTX_WORKER", writeWorker(t, `
sleep 8 &
wait
`))

	start := time.Now()
	job, err := Start(Request{
		Store:   store,
		Agent:   "codex",
		Prompt:  "Hang",
		WorkDir: repo,
		Timeout: 300 * time.Millisecond,
		GitCtx:  bin,
		Stderr:  io.Discard,
	})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("timeout waited for the child process: %s", time.Since(start))
	}
	if job == nil || job.Status != model.JobFailed || job.Error != "timed out" {
		t.Fatalf("job = %+v err = %v", job, err)
	}
}

func TestDispatchDetachFromSubdirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker is a shell script")
	}
	repo, store, bin := setupDispatch(t)
	sub := filepath.Join(repo, "pkg")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CTX_WORKER", writeWorker(t, `
"$GIT_CTX_BIN" job result "$GIT_CTX_JOB" -m "ran in the subdirectory"
`))

	job, err := Start(Request{
		Store:     store,
		Agent:     "cursor",
		Prompt:    "Work in the package directory",
		WorkDir:   sub,
		RunnerDir: repo,
		Timeout:   20 * time.Second,
		Detach:    true,
		GitCtx:    bin,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	done, err := Wait(store, job.ID, 20*time.Second)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if done.Status != model.JobDone {
		logText, _ := store.ReadJobFile(job.ID, "log.txt")
		t.Fatalf("status = %s error = %s log = %s", done.Status, done.Error, logText)
	}
}

func TestDispatchMissingWorker(t *testing.T) {
	repo, store, bin := setupDispatch(t)
	t.Setenv("GIT_CTX_WORKER", "")
	t.Setenv("PATH", t.TempDir())
	_, err := Start(Request{
		Store:   store,
		Agent:   "gemini",
		Prompt:  "Review",
		WorkDir: repo,
		GitCtx:  bin,
	})
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("got %v, want not installed", err)
	}
}

func setupDispatch(t *testing.T) (string, *storage.LocalStorage, string) {
	t.Helper()
	repo := t.TempDir()
	run(t, repo, "git", "init")
	run(t, repo, "git", "config", "user.name", "tester")
	run(t, repo, "git", "config", "user.email", "tester@example.com")

	gitDir := filepath.Join(repo, ".git")
	store, err := storage.NewLocalStorage(gitDir)
	if err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(t.TempDir(), "git-ctx")
	build := exec.Command("go", "build", "-o", bin, "github.com/jxucoder/git-context/cmd/git-ctx")
	build.Dir = repoRoot(t)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	t.Setenv("GIT_CTX_BIN", bin)
	return repo, store, bin
}

func writeWorker(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker")
	script := "#!/bin/sh\nset -eu\n" + body
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func run(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
