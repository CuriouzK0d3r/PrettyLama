//go:build !windows

package ui

import (
	"os/exec"
	"syscall"
)

// killProcessTreeOnCancel starts cmd in its own process group and makes the
// context's cancellation kill the whole group. Killing only the shell is
// not enough: shells like dash fork the command instead of exec'ing it, and
// the orphaned child keeps the output pipe open, so CombinedOutput would
// wait for it to finish on its own, ignoring the timeout.
func killProcessTreeOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// a negative pid signals the whole process group
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
