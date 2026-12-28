package dispatch

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/jxucoder/git-context/internal/model"
)

// Agent is a worker CLI the lead agent can dispatch to.
type Agent struct {
	Name     string   `json:"name"`
	Binaries []string `json:"binaries"`
	Found    string   `json:"found,omitempty"`
	Install  string   `json:"install"`
}

// Agents is the dispatch table. The first binary found on PATH is used.
var Agents = []Agent{
	{Name: "gemini", Binaries: []string{"gemini", "agy"}, Install: "Install the Gemini CLI or the Antigravity CLI (agy) and sign in."},
	{Name: "claude", Binaries: []string{"claude"}, Install: "Install Claude Code and sign in."},
	{Name: "codex", Binaries: []string{"codex"}, Install: "Install the Codex CLI and run codex login."},
	{Name: "cursor", Binaries: []string{"cursor-agent", "agent"}, Install: "Install the Cursor CLI so cursor-agent is on PATH."},
}

// Lookup resolves a user-facing agent name, including aliases.
func Lookup(name string) (Agent, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	switch key {
	case "agy":
		key = "gemini"
	case "claude-code":
		key = "claude"
	case "cursor-agent", "agent":
		key = "cursor"
	}
	for _, agent := range Agents {
		if agent.Name == key {
			return agent, nil
		}
	}
	return Agent{}, fmt.Errorf("unknown agent %q (want gemini, claude, codex, or cursor)", name)
}

// Resolve finds the worker binary. GIT_CTX_WORKER, when set, replaces every
// agent binary so tests and local wrappers can stand in for a real CLI.
func Resolve(name string) (Agent, string, error) {
	agent, err := Lookup(name)
	if err != nil {
		return Agent{}, "", err
	}
	if override := strings.TrimSpace(os.Getenv("GIT_CTX_WORKER")); override != "" {
		agent.Found = override
		return agent, override, nil
	}
	for _, bin := range agent.Binaries {
		path, err := exec.LookPath(bin)
		if err == nil {
			agent.Found = path
			return agent, path, nil
		}
	}
	return agent, "", fmt.Errorf("%s is not installed (looked for %s). %s", agent.Name, strings.Join(agent.Binaries, ", "), agent.Install)
}

// Detect reports which worker CLIs are available.
func Detect() []Agent {
	out := make([]Agent, 0, len(Agents))
	for _, agent := range Agents {
		_, path, err := Resolve(agent.Name)
		if err == nil {
			agent.Found = path
		}
		out = append(out, agent)
	}
	return out
}

// Command builds the headless invocation. The prompt argument is a short
// instruction; the full brief lives in a file the instruction names.
func Command(binary string, mode model.JobMode, workDir, instruction string) []string {
	if os.Getenv("GIT_CTX_WORKER") != "" {
		return []string{binary, instruction, string(mode), workDir}
	}
	base := binaryBase(binary)
	switch base {
	case "gemini":
		approval := "plan"
		if mode == model.JobWrite {
			approval = "auto_edit"
		}
		return []string{binary, "--approval-mode", approval, "-p", instruction}
	case "agy":
		return []string{binary, "-p", instruction}
	case "claude":
		perm := "plan"
		if mode == model.JobWrite {
			perm = "acceptEdits"
		}
		return []string{binary, "-p", instruction, "--permission-mode", perm, "--output-format", "text"}
	case "codex":
		sandbox := "read-only"
		if mode == model.JobWrite {
			sandbox = "workspace-write"
		}
		return []string{binary, "exec", "--sandbox", sandbox, "--skip-git-repo-check", "-C", workDir, instruction}
	case "cursor-agent", "agent":
		args := []string{binary, "-p", "--trust", "--workspace", workDir}
		if mode == model.JobWrite {
			args = append(args, "--force")
		} else {
			args = append(args, "--mode", "ask")
		}
		return append(args, instruction)
	default:
		return []string{binary, instruction, string(mode), workDir}
	}
}

func binaryBase(path string) string {
	base := path
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		base = path[i+1:]
	}
	return strings.TrimSuffix(base, ".exe")
}
