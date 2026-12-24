//go:build darwin && realmac

package notify_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/notify"
	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// osaRunner runs the adapter's command with the real osascript. With echo set,
// the statement that displays is replaced by one that returns what the run
// handler received; the options, the "--" and the texts stay as built.
type osaRunner struct {
	t    *testing.T
	echo bool
	last ports.Result
}

func (r *osaRunner) Run(ctx context.Context, c ports.Command) (ports.Result, error) {
	if r.echo {
		c.Args = slices.Clone(c.Args)
		i := slices.IndexFunc(c.Args, func(a string) bool { return strings.HasPrefix(a, "display notification") })
		if i < 0 {
			r.t.Fatalf("no display statement in %q", c.Args)
		}
		c.Args[i] = "return ((count of argv) as text) & (character id 31) & (item 1 of argv) & (character id 31) & (item 2 of argv)"
	}
	res, err := proc.New().Run(ctx, c)
	r.last = res
	return res, err
}

// Hostile texts reach the real osascript as texts: they arrive unchanged and
// nothing in them runs.
func TestRealMacOsascriptKeepsTextsLiteral(t *testing.T) {
	testsupport.RequireRealMac(t)
	// The checkout is under the runner's real home, where proc refuses to run.
	dir := t.TempDir()
	t.Chdir(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// Positive control: without it, a missing marker would prove nothing.
	control := filepath.Join(dir, "control")
	res, err := proc.New().Run(ctx, ports.Command{Name: "osascript", Args: []string{"-e", `do shell script "touch '` + control + `'"`}})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("control script: exit %d, %v: %s", res.ExitCode, err, res.Stderr)
	}
	if _, err := os.Stat(control); err != nil {
		t.Fatalf("control script did not create its file: %v", err)
	}

	marker := filepath.Join(dir, "MARKER")
	inject := `" & (do shell script "touch '` + marker + `'") & "`
	for _, tt := range []struct{ name, title, body string }{
		{"quotes and backslashes", `a "b" 'c'`, `\ \" \n $(true) ` + "`true`"},
		{"newlines", "line one\nline two", "a\n\nb"},
		{"leading dash", "-e", `-e do shell script "touch '` + marker + `'"`},
		{"double dash", "--", "-l"},
		{"injection", inject, inject},
		{"non ASCII", "actualización", "ñ — ✓"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, echo := range []bool{false, true} {
				r := &osaRunner{t: t, echo: echo}
				if err := notify.NewAppleScript(r).Notify(ctx, tt.title, tt.body); err != nil {
					t.Fatalf("Notify (echo %v) = %v", echo, err)
				}
				if echo {
					want := "2\x1f" + tt.title + "\x1f" + tt.body + "\n"
					if got := string(r.last.Stdout); got != want {
						t.Errorf("ASSUMPTION \"osascript consumes -- and passes the texts literally\" failed: got %q, want %q", got, want)
					}
				}
				if _, err := os.Lstat(marker); !os.IsNotExist(err) {
					t.Fatalf("a text was executed (echo %v): %v", echo, err)
				}
			}
		})
	}
}
