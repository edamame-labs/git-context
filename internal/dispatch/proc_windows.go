//go:build windows

package dispatch

import (
	"os"
	"os/exec"
)

func detach(cmd *exec.Cmd) {}

func isolate(cmd *exec.Cmd) {}

func killPID(pid int) error {
	if pid <= 0 {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On Windows, FindProcess opens a handle even for a dead pid only in
	// some versions. Kill with signal 0 is not available, so treat a
	// successful Open as alive and let the runner record the real exit.
	return proc != nil
}
