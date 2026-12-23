//go:build linux

package proc_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func TestRunNoTerminalKillsEntireProcessGroup(t *testing.T) {
	tests := []struct {
		name    string
		trigger func(t *testing.T) (context.Context, context.CancelFunc, error)
	}{
		{
			name: "on cancel",
			trigger: func(t *testing.T) (context.Context, context.CancelFunc, error) {
				ctx, cancel := context.WithCancel(t.Context())
				return ctx, cancel, context.Canceled
			},
		},
		{
			name: "on deadline",
			trigger: func(t *testing.T) (context.Context, context.CancelFunc, error) {
				ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
				return ctx, cancel, context.DeadlineExceeded
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			parentFile := filepath.Join(dir, "parent.pid")
			childFile := filepath.Join(dir, "child.pid")
			script := fmt.Sprintf("echo $$ > %s; sleep 30 & echo $! > %s; wait", parentFile, childFile)

			ctx, cancel, wantErr := tt.trigger(t)
			defer cancel()

			errCh := make(chan error, 1)
			go func() {
				_, err := proc.New().Run(ctx, ports.Command{
					Name:       "sh",
					Args:       []string{"-c", script},
					Dir:        dir,
					NoTerminal: true,
				})
				errCh <- err
			}()

			parentPID := waitForPID(t, parentFile)
			childPID := waitForPID(t, childFile)
			if !procAlive(childPID) {
				t.Fatalf("child pid %d is not alive before %s", childPID, tt.name)
			}

			if errors.Is(wantErr, context.Canceled) {
				cancel()
			}

			select {
			case err := <-errCh:
				if !errors.Is(err, wantErr) {
					t.Fatalf("Run() error = %v, want %v", err, wantErr)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("Run() did not return after %s", tt.name)
			}

			if !waitForExit(parentPID, 2*time.Second) {
				t.Errorf("parent pid %d is still alive after %s", parentPID, tt.name)
			}
			if !waitForExit(childPID, 2*time.Second) {
				t.Errorf("child pid %d is still alive after %s", childPID, tt.name)
			}
		})
	}
}

func waitForPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			s := strings.TrimSpace(string(data))
			if s != "" && strings.HasSuffix(string(data), "\n") {
				pid, err := strconv.Atoi(s)
				if err != nil {
					t.Fatalf("parse pid %q: %v", s, err)
				}
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pid file %s", path)
	return 0
}

func procAlive(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return false
	}
	fields := strings.Fields(string(data[end+1:]))
	return len(fields) > 0 && fields[0] != "Z"
}

func waitForExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !procAlive(pid) {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return !procAlive(pid)
}
