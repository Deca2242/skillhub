package notify

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

// TestNotifierContract runs the shared ports.Notifier contract suite against
// both the in-memory fake and the notify-send adapter (backed by fake ProcessRunner).
func TestNotifierContract(t *testing.T) {
	boom := errors.New("notify failed")

	impls := []struct {
		name string
		new  func(title, body string, fail bool) ports.Notifier
	}{
		{
			name: "fakes.Notifier",
			new: func(_ string, _ string, fail bool) ports.Notifier {
				n := fakes.NewNotifier()
				if fail {
					n.Fail = func(fakes.Call) error { return boom }
				}
				return n
			},
		},
		{
			name: "notify.Notifier",
			new: func(title, body string, fail bool) ports.Notifier {
				runner := fakes.NewProcessRunner()
				res := ports.Result{ExitCode: 0}
				var runErr error
				if fail {
					res = ports.Result{ExitCode: 1, Stderr: []byte("no dbus")}
					runErr = boom
				}
				runner.Expect(
					ports.Command{Name: "notify-send", Args: []string{"--", title, body}},
					res,
					runErr,
				)
				return New(runner)
			},
		},
	}

	for _, impl := range impls {
		t.Run(impl.name, func(t *testing.T) {
			t.Run("success", func(t *testing.T) {
				n := impl.new("Actualizaciones disponibles", "Hay 2 skills con cambios", false)
				if err := n.Notify(context.Background(), "Actualizaciones disponibles", "Hay 2 skills con cambios"); err != nil {
					t.Fatalf("Notify: %v", err)
				}
			})

			t.Run("failure", func(t *testing.T) {
				n := impl.new("t", "b", true)
				if err := n.Notify(context.Background(), "t", "b"); err == nil {
					t.Fatal("Notify() = nil, want error")
				}
			})
		})
	}
}

func TestNotifySendsExpectedCommand(t *testing.T) {
	runner := fakes.NewProcessRunner()
	wantCmd := ports.Command{
		Name: "notify-send",
		Args: []string{"--", "Actualizaciones disponibles", "Hay 2 skills con cambios"},
	}
	runner.Expect(wantCmd, ports.Result{ExitCode: 0}, nil)

	n := New(runner)
	if err := n.Notify(context.Background(), "Actualizaciones disponibles", "Hay 2 skills con cambios"); err != nil {
		t.Fatalf("Notify: %v", err)
	}

	got := runner.Commands()
	if len(got) != 1 {
		t.Fatalf("Commands() count = %d, want 1", len(got))
	}
	if got[0].Name != wantCmd.Name || !reflect.DeepEqual(got[0].Args, wantCmd.Args) {
		t.Fatalf("Command = %+v, want %+v", got[0], wantCmd)
	}
	if unused := runner.Unused(); len(unused) != 0 {
		t.Fatalf("Unused expectations: %v", unused)
	}
}

func TestNotifyPropagatesErrors(t *testing.T) {
	boom := errors.New("runner failed")

	tests := []struct {
		name   string
		result ports.Result
		runErr error
	}{
		{name: "runner error", runErr: boom},
		{name: "non-zero exit", result: ports.Result{ExitCode: 1, Stderr: []byte("no dbus")}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := fakes.NewProcessRunner()
			runner.Expect(
				ports.Command{Name: "notify-send", Args: []string{"--", "t", "b"}},
				tt.result,
				tt.runErr,
			)
			n := New(runner)
			err := n.Notify(context.Background(), "t", "b")
			if err == nil {
				t.Fatal("Notify() = nil, want error")
			}
			if tt.runErr != nil && !errors.Is(err, tt.runErr) {
				t.Fatalf("Notify() err = %v, want %v", err, tt.runErr)
			}
		})
	}
}

type deadlineRecordingRunner struct {
	inner     ports.ProcessRunner
	deadlines []time.Time
	has       []bool
}

func (r *deadlineRecordingRunner) Run(ctx context.Context, cmd ports.Command) (ports.Result, error) {
	d, ok := ctx.Deadline()
	r.deadlines = append(r.deadlines, d)
	r.has = append(r.has, ok)
	return r.inner.Run(ctx, cmd)
}

func TestNotifyAppliesDefaultTimeoutWhenContextHasNoDeadline(t *testing.T) {
	inner := fakes.NewProcessRunner()
	inner.ExpectAlways(
		ports.Command{Name: "notify-send", Args: []string{"--", "t", "b"}},
		ports.Result{ExitCode: 0},
		nil,
	)
	rec := &deadlineRecordingRunner{inner: inner}
	n := New(rec)

	if err := n.Notify(context.Background(), "t", "b"); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if len(rec.has) != 1 || !rec.has[0] {
		t.Fatalf("expected default deadline when ctx has none, got has=%v", rec.has)
	}

	explicit := time.Now().Add(250 * time.Millisecond)
	ctx, cancel := context.WithDeadline(context.Background(), explicit)
	defer cancel()
	if err := n.Notify(ctx, "t", "b"); err != nil {
		t.Fatalf("Notify with explicit deadline: %v", err)
	}
	if len(rec.has) != 2 || !rec.has[1] || !rec.deadlines[1].Equal(explicit) {
		t.Fatalf("expected explicit deadline %v preserved, got %v (has=%v)", explicit, rec.deadlines[1], rec.has[1])
	}
}

func TestAppleScriptPassesTheTextsOnlyAsArguments(t *testing.T) {
	for name, texts := range map[string][2]string{
		"plain":    {"Actualizaciones", "Hay 2 skills"},
		"quotes":   {`a "b" 'c'`, `" & (do shell script "id") & "`},
		"newlines": {"a\nb", "c\r\nd"},
		"slashes":  {`a\b/c`, `\" \\`},
		"dashes":   {"-e", "--x"},
		"one dash": {"-", "-l AppleScript"},
		"empty":    {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			runner := fakes.NewProcessRunner()
			want := ports.Command{Name: "osascript", Args: []string{
				"-e", "on run argv",
				"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
				"-e", "end run",
				"--", texts[0], texts[1],
			}}
			runner.Expect(want, ports.Result{}, nil)
			if err := NewAppleScript(runner).Notify(context.Background(), texts[0], texts[1]); err != nil {
				t.Fatalf("Notify() = %v", err)
			}
			got := runner.Commands()
			if len(got) != 1 || !reflect.DeepEqual(got[0].Args, want.Args) {
				t.Errorf("commands = %v, want %v", got, want)
			}
		})
	}
}

func TestAppleScriptReportsFailures(t *testing.T) {
	runner := fakes.NewProcessRunner()
	runner.Expect(ports.Command{Name: "osascript", Args: []string{
		"-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", "--", "t", "b",
	}}, ports.Result{ExitCode: 1, Stderr: []byte("not allowed")}, nil)
	err := NewAppleScript(runner).Notify(context.Background(), "t", "b")
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("Notify() = %v, want the osascript failure", err)
	}
}
