//go:build unix

package proc

import (
	"os"
	"os/exec"
	"testing"
)

func TestDetachTerminalCancelGuardsUnstartedProcess(t *testing.T) {
	for _, tt := range []struct {
		name string
		proc *os.Process
	}{
		{name: "nil process", proc: nil},
		{name: "zero pid", proc: &os.Process{Pid: 0}},
		{name: "negative pid", proc: &os.Process{Pid: -1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command("true")
			detachTerminal(cmd)
			if cmd.Cancel == nil {
				t.Fatal("detachTerminal did not set cmd.Cancel")
			}
			cmd.Process = tt.proc
			if err := cmd.Cancel(); err != nil {
				t.Fatalf("Cancel() = %v, want nil", err)
			}
		})
	}
}
