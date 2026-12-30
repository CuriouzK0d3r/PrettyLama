//go:build windows

package ui

import "os/exec"

// killProcessTreeOnCancel is a no-op on Windows: the default cancel kills
// cmd.exe, and the caller's WaitDelay stops waiting on pipes still held by
// any children.
func killProcessTreeOnCancel(cmd *exec.Cmd) {}
