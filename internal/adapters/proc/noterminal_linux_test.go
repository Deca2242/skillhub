package proc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// TestRunNoTerminalStartsANewSession pins that a NoTerminal command leads a
// session of its own, so it has no controlling terminal to prompt on, while
// any other command keeps sharing the caller's session as before.
func TestRunNoTerminalStartsANewSession(t *testing.T) {
	for _, tt := range []struct {
		name       string
		noTerminal bool
		wantLeader bool
	}{
		{name: "no terminal", noTerminal: true, wantLeader: true},
		{name: "default", noTerminal: false, wantLeader: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := ports.Command{
				Name:       "sh",
				Args:       []string{"-c", "exec cat /proc/self/stat"},
				Dir:        t.TempDir(),
				NoTerminal: tt.noTerminal,
			}
			res, err := proc.New().Run(context.Background(), cmd)
			if err != nil || res.ExitCode != 0 {
				t.Fatalf("Run() = %+v, %v; want exit 0", res, err)
			}
			pid, session := statPIDAndSession(t, string(res.Stdout))
			if leader := pid == session; leader != tt.wantLeader {
				t.Errorf("pid %s, session %s: session leader = %t; want %t", pid, session, leader, tt.wantLeader)
			}
		})
	}
}

// statPIDAndSession reads the pid and session id from a /proc/<pid>/stat
// line: "pid (comm) state ppid pgrp session ...".
func statPIDAndSession(t *testing.T, stat string) (pid, session string) {
	t.Helper()
	pid, _, _ = strings.Cut(stat, " ")
	end := strings.LastIndex(stat, ")")
	fields := strings.Fields(stat[end+1:])
	if end < 0 || len(fields) < 4 {
		t.Fatalf("unexpected /proc/self/stat: %q", stat)
	}
	return pid, fields[3]
}
