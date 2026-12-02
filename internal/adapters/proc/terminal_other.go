//go:build !unix

package proc

import "os/exec"

// detachTerminal is a no-op where Unix sessions do not exist.
func detachTerminal(*exec.Cmd) {}
