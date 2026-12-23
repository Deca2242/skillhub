//go:build unix

package proc

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// detachTerminal makes cmd lead a new session, which has no controlling
// terminal, and arranges for cancellation to kill the entire process group
// so descendants such as ssh or git-remote-https cannot outlive it.
func detachTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil || cmd.Process.Pid <= 0 {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
