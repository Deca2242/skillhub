package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var _ ports.Notifier = (*AppleScript)(nil)

// AppleScript sends desktop notifications on macOS via osascript. The script
// is fixed: title and body reach it only as the arguments of its run handler,
// so no text is ever read as AppleScript.
type AppleScript struct {
	runner ports.ProcessRunner
}

// NewAppleScript builds an AppleScript that runs osascript through runner.
func NewAppleScript(runner ports.ProcessRunner) *AppleScript {
	return &AppleScript{runner: runner}
}

// Notify sends a desktop notification with title and body.
func (n *AppleScript) Notify(ctx context.Context, title, body string) error {
	if n.runner == nil {
		return errors.New("notify: process runner is nil")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCommandTimeout)
		defer cancel()
	}
	res, err := n.runner.Run(ctx, ports.Command{
		Name: "osascript",
		// "--" ends the options: a title that starts with "-" stays a text.
		Args: []string{
			"-e", "on run argv",
			"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
			"-e", "end run",
			"--", title, body,
		},
	})
	if err != nil {
		return fmt.Errorf("osascript: %w", err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("osascript exited %d: %s", res.ExitCode, strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}
