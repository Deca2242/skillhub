package tui

import (
	"io"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/app"
)

// HandleSignalsForTest makes m handle signals, as Run does.
func (m *Model) HandleSignalsForTest() { m.stop = newStopper() }

// SignalForTest delivers sig to m, as Run's watcher does.
func (m *Model) SignalForTest(sig os.Signal) tea.Cmd {
	if !m.stop.signal(sig) {
		return nil
	}
	_, cmd := m.Update(stopMsg{})
	return cmd
}

// ExitCodeForTest is what Run would return.
func (m *Model) ExitCodeForTest() int { return m.stop.exitCode() }

// WriteWaitForTest is how long Run waits for a write after a signal.
func WriteWaitForTest() time.Duration { return defaultRunConfig(nil).writeWait }

// IsTerminalForTest is what decides whether the input can be lost.
var IsTerminalForTest = isTerminal

// RunForTest is Run with injected signals and waits.
func RunForTest(a *app.App, stdin io.Reader, stdout, stderr io.Writer, signals <-chan os.Signal, writeWait, quitWait time.Duration) int {
	return run(a, stdin, stdout, stderr, runConfig{signals: signals, writeWait: writeWait, quitWait: quitWait})
}
