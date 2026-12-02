//go:build unix

package proc

import (
	"os/exec"
	"syscall"
)

// detachTerminal makes cmd lead a new session, which has no controlling
// terminal.
func detachTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
