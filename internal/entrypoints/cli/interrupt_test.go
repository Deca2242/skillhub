package cli_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/cli"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/critical"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// notifyWriter is a concurrency-safe bytes.Buffer that signals ch on every
// Write so tests synchronize on output instead of sleeping.
type notifyWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
	ch  chan string
}

func newNotifyWriter() *notifyWriter {
	return &notifyWriter{ch: make(chan string, 64)}
}

func (w *notifyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	s := w.buf.String()
	w.mu.Unlock()
	select {
	case w.ch <- s:
	default:
	}
	return n, err
}

func (w *notifyWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func (w *notifyWriter) waitFor(t *testing.T, substr string, count int) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		if strings.Count(w.String(), substr) >= count {
			return
		}
		select {
		case <-w.ch:
		case <-deadline:
			t.Fatalf("timed out waiting for %d occurrence(s) of %q in output:\n%s", count, substr, w.String())
		}
	}
}

func waitEntered(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for hook to be entered")
	}
}

type blockingGitHub struct {
	*fakes.GitHub
	entered chan struct{}
	once    sync.Once
}

func (g *blockingGitHub) ResolveCommit(ctx context.Context, repo, ref string) (string, error) {
	g.once.Do(func() { close(g.entered) })
	<-ctx.Done()
	return "", ctx.Err()
}

type pauseSettingsStore struct {
	ports.SettingsStore
	entered chan struct{}
	release chan struct{}
	saveErr error
	once    sync.Once
}

func (s *pauseSettingsStore) Save(st domain.Settings) error {
	s.once.Do(func() { close(s.entered) })
	<-s.release
	if s.saveErr != nil {
		return s.saveErr
	}
	return s.SettingsStore.Save(st)
}

type pauseRenameFiles struct {
	ports.FileOps
	match   string
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *pauseRenameFiles) Rename(oldPath, newPath string) error {
	if strings.Contains(newPath, f.match) {
		f.once.Do(func() { close(f.entered) })
		<-f.release
	}
	return f.FileOps.Rename(oldPath, newPath)
}

func (f *pauseRenameFiles) WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if strings.Contains(path, f.match) {
		f.once.Do(func() { close(f.entered) })
		<-f.release
	}
	return f.FileOps.WriteFileAtomic(path, data, perm)
}

// TestInterruptReadCancelsAndSecondExits covers row 1 of docs/design-v4.md
// section 6: first signal cancels a read/check and returns 130 (SIGINT) or
// 143 (SIGTERM) without English context errors; a second signal exits
// immediately.
func TestInterruptReadCancelsAndSecondExits(t *testing.T) {
	for _, tc := range []struct {
		name string
		sig  os.Signal
		want int
	}{
		{"SIGINT", os.Interrupt, 130},
		{"SIGTERM", syscall.SIGTERM, 143},
		{"SIGHUP", syscall.SIGHUP, 129},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.standard("alpha")
			entered := make(chan struct{})
			bg := &blockingGitHub{GitHub: f.gh, entered: entered}
			f.deps = func(d *app.Deps) { d.GitHub = bg }

			sigCh := make(chan os.Signal, 2)
			var exited atomic.Int32
			stdout, stderr := newNotifyWriter(), newNotifyWriter()
			done := make(chan int, 1)
			go func() {
				done <- cli.Run([]string{"check"}, cli.Env{
					Stdin:   strings.NewReader(""),
					Stdout:  stdout,
					Stderr:  stderr,
					Signals: sigCh,
					Exit:    func(code int) { exited.Store(int32(code)) },
					NewApp:  f.newApp,
				})
			}()

			waitEntered(t, entered)
			sigCh <- tc.sig

			select {
			case code := <-done:
				if code != tc.want {
					t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tc.want, stdout.String(), stderr.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("check did not stop after first signal")
			}
			out := stdout.String() + stderr.String()
			if strings.Contains(strings.ToLower(out), "context canceled") {
				t.Errorf("raw English context error leaked to user:\n%s", out)
			}
			if !strings.Contains(stderr.String(), text.CLIMsgCanceled) {
				t.Errorf("stderr = %q, want %q", stderr.String(), text.CLIMsgCanceled)
			}
			if exited.Load() != 0 {
				t.Errorf("Exit called on first signal with %d", exited.Load())
			}
		})
	}

	t.Run("second signal exits immediately outside critical section", func(t *testing.T) {
		f := newFixture(t)
		f.standard("alpha")
		entered := make(chan struct{})
		release := make(chan struct{})
		// Block without reacting to ctx cancellation so the second signal hits
		// while the command is still running outside any critical section.
		f.deps = func(d *app.Deps) {
			d.GitHub = &unresponsiveGitHub{GitHub: f.gh, entered: entered, release: release}
		}

		sigCh := make(chan os.Signal, 2)
		exitCh := make(chan int, 1)
		stdout, stderr := newNotifyWriter(), newNotifyWriter()
		done := make(chan int, 1)
		go func() {
			done <- cli.Run([]string{"check"}, cli.Env{
				Stdin:   strings.NewReader(""),
				Stdout:  stdout,
				Stderr:  stderr,
				Signals: sigCh,
				Exit:    func(code int) { exitCh <- code },
				NewApp:  f.newApp,
			})
		}()

		waitEntered(t, entered)
		sigCh <- os.Interrupt
		sigCh <- os.Interrupt

		select {
		case code := <-exitCh:
			if code != 130 {
				t.Errorf("second-signal exit code = %d, want 130", code)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("second signal did not trigger immediate exit")
		}
		close(release)
		<-done
	})
}

// TestInterruptRepeatedHangup: a closing terminal can deliver SIGHUP twice
// (the kernel and the shell), which is not somebody insisting.
func TestInterruptRepeatedHangup(t *testing.T) {
	f := newFixture(t)
	f.standard("alpha")
	entered, release := make(chan struct{}), make(chan struct{})
	f.deps = func(d *app.Deps) {
		d.GitHub = &unresponsiveGitHub{GitHub: f.gh, entered: entered, release: release}
	}
	sigCh := make(chan os.Signal, 2)
	exitCh := make(chan int, 1)
	done := make(chan int, 1)
	go func() {
		done <- cli.Run([]string{"check"}, cli.Env{
			Stdin: strings.NewReader(""), Stdout: newNotifyWriter(), Stderr: newNotifyWriter(),
			Signals: sigCh, Exit: func(code int) { exitCh <- code }, NewApp: f.newApp,
		})
	}()
	waitEntered(t, entered)
	sigCh <- syscall.SIGHUP
	sigCh <- syscall.SIGHUP
	select {
	case code := <-exitCh:
		t.Errorf("a second SIGHUP exited at once with %d", code)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if code := <-done; code != 129 {
		t.Errorf("exit code = %d, want 129", code)
	}
}

type unresponsiveGitHub struct {
	*fakes.GitHub
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *unresponsiveGitHub) ResolveCommit(ctx context.Context, repo, ref string) (string, error) {
	g.once.Do(func() { close(g.entered) })
	<-g.release
	return "", ctx.Err()
}

// TestInterruptConfirmPrompt covers row 2 of docs/design-v4.md section 6:
// a signal at the confirmation prompt counts as "no", stops waiting without
// Enter, leaves nothing changed, and never leaks a goroutine that eats the
// next command's input in the same process.
func TestInterruptConfirmPrompt(t *testing.T) {
	for _, tc := range []struct {
		name string
		sig  os.Signal
		want int
	}{
		{"SIGINT", os.Interrupt, 130},
		{"SIGTERM", syscall.SIGTERM, 143},
		{"SIGHUP", syscall.SIGHUP, 129},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.standard("alpha")
			v1 := f.installedSHA("alpha")
			f.ok("check")

			pr, pw, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer pr.Close()
			defer pw.Close()

			sigCh := make(chan os.Signal, 2)
			stdout, stderr := newNotifyWriter(), newNotifyWriter()
			done := make(chan int, 1)
			go func() {
				done <- cli.Run([]string{"updates", "apply", "alpha"}, cli.Env{
					Stdin:       pr,
					Stdout:      stdout,
					Stderr:      stderr,
					Interactive: true,
					Signals:     sigCh,
					Exit:        func(int) {},
					NewApp:      f.newApp,
				})
			}()

			stdout.waitFor(t, text.CLIMsgConfirmApply, 1)
			beforeGoroutines := runtime.NumGoroutine()
			sigCh <- tc.sig

			select {
			case code := <-done:
				if code != tc.want {
					t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tc.want, stdout.String(), stderr.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("confirm prompt blocked waiting for Enter after signal")
			}
			if got := runtime.NumGoroutine(); got > beforeGoroutines {
				t.Errorf("confirm leaked goroutine(s): before=%d after=%d", beforeGoroutines, got)
			}
			if got := f.installedSHA("alpha"); got != v1 {
				t.Fatalf("skill changed after interrupted confirmation: got %s, want %s", got, v1)
			}
			if !strings.Contains(stderr.String(), text.CLIMsgNotConfirmed) {
				t.Errorf("stderr = %q, want %q", stderr.String(), text.CLIMsgNotConfirmed)
			}
			if _, ok, err := f.state().Operation(); err != nil || ok {
				t.Errorf("pending operation after interrupted confirmation: ok=%v err=%v", ok, err)
			}

			// A second command in the same process reading from the exact same
			// pipe must receive its input intact (no leaked goroutine eating it).
			if _, err := io.WriteString(pw, "s\n"); err != nil {
				t.Fatal(err)
			}
			stdout2, stderr2 := newNotifyWriter(), newNotifyWriter()
			code2 := cli.Run([]string{"updates", "apply", "alpha"}, cli.Env{
				Stdin:       pr,
				Stdout:      stdout2,
				Stderr:      stderr2,
				Interactive: true,
				NewApp:      f.newApp,
			})
			if code2 != 0 {
				t.Fatalf("second command exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code2, stdout2.String(), stderr2.String())
			}
			if f.installedSHA("alpha") == v1 {
				t.Error("second command did not apply alpha; previous confirm leaked a reader?")
			}
		})
	}
}

// TestInterruptSingleWriteFinishesAndRepeatsWarning covers row 3 of
// docs/design-v4.md section 6 and SetSettingContext: inside a critical
// section, the first signal prints "terminando el cambio…", the second repeats
// it without exiting, and the single write finishes with its own exit code.
func TestInterruptSingleWriteFinishesAndRepeatsWarning(t *testing.T) {
	t.Run("settings set finishes and repeats warning", func(t *testing.T) {
		f := newFixture(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		baseSettings := settings.New(f.home.Paths())
		f.deps = func(d *app.Deps) {
			d.Settings = &pauseSettingsStore{SettingsStore: baseSettings, entered: entered, release: release}
		}

		sigCh := make(chan os.Signal, 2)
		var exited atomic.Int32
		stdout, stderr := newNotifyWriter(), newNotifyWriter()
		done := make(chan int, 1)
		go func() {
			done <- cli.Run([]string{"settings", "set", "check_interval", "2h"}, cli.Env{
				Stdin:   strings.NewReader(""),
				Stdout:  stdout,
				Stderr:  stderr,
				Signals: sigCh,
				Exit:    func(code int) { exited.Store(int32(code)) },
				NewApp:  f.newApp,
			})
		}()

		waitEntered(t, entered)
		sigCh <- os.Interrupt
		stderr.waitFor(t, "terminando el cambio…", 1)
		sigCh <- os.Interrupt
		stderr.waitFor(t, "terminando el cambio…", 2)
		if exited.Load() != 0 {
			t.Fatalf("Exit called inside critical section with %d", exited.Load())
		}
		close(release)

		select {
		case code := <-done:
			if code != 0 {
				t.Fatalf("exit code = %d, want 0 (single write finished)\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("settings set did not finish after release")
		}
		s, err := baseSettings.Load()
		if err != nil {
			t.Fatal(err)
		}
		if s.CheckInterval != 2*time.Hour {
			t.Errorf("check_interval = %v, want 2h", s.CheckInterval)
		}
	})

	t.Run("english warning inside critical section", func(t *testing.T) {
		text.UseLanguage("en")
		t.Cleanup(func() { text.UseLanguage("es") })

		f := newFixture(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		baseSettings := settings.New(f.home.Paths())
		f.deps = func(d *app.Deps) {
			d.Settings = &pauseSettingsStore{SettingsStore: baseSettings, entered: entered, release: release}
		}

		sigCh := make(chan os.Signal, 2)
		stdout, stderr := newNotifyWriter(), newNotifyWriter()
		done := make(chan int, 1)
		go func() {
			done <- cli.Run([]string{"settings", "set", "check_interval", "3h"}, cli.Env{
				Stdin:   strings.NewReader(""),
				Stdout:  stdout,
				Stderr:  stderr,
				Signals: sigCh,
				Exit:    func(int) {},
				NewApp:  f.newApp,
			})
		}()

		waitEntered(t, entered)
		sigCh <- os.Interrupt
		stderr.waitFor(t, "finishing the change…", 1)
		close(release)
		if code := <-done; code != 0 {
			t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr.String())
		}
	})

	t.Run("single write error keeps exit 2 after signal", func(t *testing.T) {
		f := newFixture(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		baseSettings := settings.New(f.home.Paths())
		f.deps = func(d *app.Deps) {
			d.Settings = &pauseSettingsStore{
				SettingsStore: baseSettings,
				entered:       entered,
				release:       release,
				saveErr:       errors.New("disk full"),
			}
		}

		sigCh := make(chan os.Signal, 2)
		stdout, stderr := newNotifyWriter(), newNotifyWriter()
		done := make(chan int, 1)
		go func() {
			done <- cli.Run([]string{"settings", "set", "check_interval", "5h"}, cli.Env{
				Stdin:   strings.NewReader(""),
				Stdout:  stdout,
				Stderr:  stderr,
				Signals: sigCh,
				Exit:    func(int) {},
				NewApp:  f.newApp,
			})
		}()

		waitEntered(t, entered)
		sigCh <- os.Interrupt
		stderr.waitFor(t, "terminando el cambio…", 1)
		close(release)

		code := <-done
		if code != 2 {
			t.Fatalf("exit code = %d, want 2 (write's own exit code)\nstderr:\n%s", code, stderr.String())
		}
		if strings.Contains(strings.ToLower(stderr.String()), "context canceled") {
			t.Errorf("raw English context error leaked:\n%s", stderr.String())
		}
	})

	t.Run("single updates apply finishes with exit 0", func(t *testing.T) {
		f := newFixture(t)
		v2 := f.standard("alpha")["alpha"]
		f.ok("check")

		p := f.home.Paths()
		files := fsadapter.NewFileOps(p.Guard())
		entered := make(chan struct{})
		release := make(chan struct{})
		f.deps = func(d *app.Deps) {
			d.Files = &pauseRenameFiles{FileOps: files, match: filepath.Join("skills", "alpha"), entered: entered, release: release}
		}

		sigCh := make(chan os.Signal, 2)
		var exited atomic.Int32
		stdout, stderr := newNotifyWriter(), newNotifyWriter()
		done := make(chan int, 1)
		go func() {
			done <- cli.Run([]string{"updates", "apply", "alpha", "--yes"}, cli.Env{
				Stdin:   strings.NewReader(""),
				Stdout:  stdout,
				Stderr:  stderr,
				Signals: sigCh,
				Exit:    func(code int) { exited.Store(int32(code)) },
				NewApp:  f.newApp,
			})
		}()

		waitEntered(t, entered)
		sigCh <- os.Interrupt
		stderr.waitFor(t, "terminando el cambio…", 1)
		sigCh <- os.Interrupt
		stderr.waitFor(t, "terminando el cambio…", 2)
		if exited.Load() != 0 {
			t.Fatalf("Exit called inside critical section with %d", exited.Load())
		}
		close(release)

		code := <-done
		if code != 0 {
			t.Fatalf("exit code = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
		}
		if got := f.installedSHA("alpha"); got != v2 {
			t.Errorf("alpha SHA = %s, want %s", got, v2)
		}
		if _, ok, err := f.state().Operation(); err != nil || ok {
			t.Errorf("pending operation left: ok=%v err=%v", ok, err)
		}
	})
}

// TestInterruptApplyAllFinishesCurrentAndSkipsRest covers row 4 of
// docs/design-v4.md section 6.
func TestInterruptApplyAllFinishesCurrentAndSkipsRest(t *testing.T) {
	for _, tc := range []struct {
		name string
		sig  os.Signal
		want int
	}{
		{"SIGINT", os.Interrupt, 130},
		{"SIGTERM", syscall.SIGTERM, 143},
		{"SIGHUP", syscall.SIGHUP, 129},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			names := []string{"alpha", "beta", "gamma"}
			v1Files := map[string]map[string]string{}
			for _, n := range names {
				v1Files[n] = skillFiles(n, "v1")
				f.publish(n, v1Files[n])
			}
			f.installLock(names, v1Files)
			v1 := map[string]string{}
			v2 := map[string]string{}
			for _, n := range names {
				v1[n] = f.installedSHA(n)
				v2[n] = f.publish(n, skillFiles(n, "v2"))
			}
			f.ok("check")

			p := f.home.Paths()
			files := fsadapter.NewFileOps(p.Guard())
			entered := make(chan struct{})
			release := make(chan struct{})
			f.deps = func(d *app.Deps) {
				d.Files = &pauseRenameFiles{FileOps: files, match: filepath.Join("skills", "alpha"), entered: entered, release: release}
			}

			sigCh := make(chan os.Signal, 2)
			var exited atomic.Int32
			stdout, stderr := newNotifyWriter(), newNotifyWriter()
			done := make(chan int, 1)
			go func() {
				done <- cli.Run([]string{"updates", "apply", "--all", "--yes"}, cli.Env{
					Stdin:   strings.NewReader(""),
					Stdout:  stdout,
					Stderr:  stderr,
					Signals: sigCh,
					Exit:    func(code int) { exited.Store(int32(code)) },
					NewApp:  f.newApp,
				})
			}()

			waitEntered(t, entered)
			sigCh <- tc.sig
			stderr.waitFor(t, "terminando el cambio…", 1)
			sigCh <- tc.sig
			stderr.waitFor(t, "terminando el cambio…", 2)
			if exited.Load() != 0 {
				t.Fatalf("Exit called inside critical section with %d", exited.Load())
			}
			close(release)

			code := <-done
			if code != tc.want {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tc.want, stdout.String(), stderr.String())
			}
			if got := f.installedSHA("alpha"); got != v2["alpha"] {
				t.Errorf("alpha SHA = %s, want v2 %s", got, v2["alpha"])
			}
			if got := f.installedSHA("beta"); got != v1["beta"] {
				t.Errorf("beta SHA = %s, want v1 %s (must not start)", got, v1["beta"])
			}
			if got := f.installedSHA("gamma"); got != v1["gamma"] {
				t.Errorf("gamma SHA = %s, want v1 %s (must not start)", got, v1["gamma"])
			}
			if _, ok, err := f.state().Operation(); err != nil || ok {
				t.Errorf("pending operation left: ok=%v err=%v", ok, err)
			}
			out := stdout.String()
			if !strings.Contains(out, "alpha") || !strings.Contains(out, "beta") || !strings.Contains(out, "gamma") {
				t.Errorf("stdout must report what was applied and what was not:\n%s", out)
			}
			if !strings.Contains(out, "aplicada:") {
				t.Errorf("stdout must report alpha as applied:\n%s", out)
			}
			if strings.Contains(strings.ToLower(out+stderr.String()), "context canceled") {
				t.Errorf("raw English context error leaked:\n%s\n%s", out, stderr.String())
			}
		})
	}
	t.Run("single candidate with --all finishes with exit 0", func(t *testing.T) {
		f := newFixture(t)
		v2 := f.standard("alpha")["alpha"]
		f.ok("check")

		p := f.home.Paths()
		files := fsadapter.NewFileOps(p.Guard())
		entered := make(chan struct{})
		release := make(chan struct{})
		f.deps = func(d *app.Deps) {
			d.Files = &pauseRenameFiles{FileOps: files, match: filepath.Join("skills", "alpha"), entered: entered, release: release}
		}

		sigCh := make(chan os.Signal, 2)
		stdout, stderr := newNotifyWriter(), newNotifyWriter()
		done := make(chan int, 1)
		go func() {
			done <- cli.Run([]string{"updates", "apply", "--all", "--yes"}, cli.Env{
				Stdin:   strings.NewReader(""),
				Stdout:  stdout,
				Stderr:  stderr,
				Signals: sigCh,
				Exit:    func(int) {},
				NewApp:  f.newApp,
			})
		}()

		waitEntered(t, entered)
		sigCh <- os.Interrupt
		stderr.waitFor(t, "terminando el cambio…", 1)
		close(release)

		if code := <-done; code != 0 {
			t.Fatalf("single-candidate --all exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
		}
		if got := f.installedSHA("alpha"); got != v2 {
			t.Errorf("alpha SHA = %s, want %s", got, v2)
		}
	})
}

// TestInterruptSecondSignalAfterConfirmExits verifies that a second signal
// outside a critical section triggers Exit even during cleanup after a
// canceled prompt.
func TestInterruptGateRefusesAfterSignal(t *testing.T) {
	f := newFixture(t)
	entered := make(chan struct{})
	var gateErr atomic.Value
	f.deps = func(d *app.Deps) {
		d.GitHub = &gateCheckGitHub{GitHub: f.gh, entered: entered, gateErr: &gateErr}
	}
	f.standard("alpha")
	sigCh := make(chan os.Signal, 2)
	done := make(chan int, 1)
	go func() {
		done <- cli.Run([]string{"check"}, cli.Env{
			Stdin:   strings.NewReader(""),
			Stdout:  newNotifyWriter(),
			Stderr:  newNotifyWriter(),
			Signals: sigCh,
			Exit:    func(int) {},
			NewApp:  f.newApp,
		})
	}()
	waitEntered(t, entered)
	sigCh <- os.Interrupt
	<-done
	got, _ := gateErr.Load().(error)
	if !errors.Is(got, critical.ErrRefused) || !errors.Is(got, context.Canceled) {
		t.Errorf("critical.Enter after signal = %v, want critical.ErrRefused wrapping context.Canceled", got)
	}
}

type gateCheckGitHub struct {
	*fakes.GitHub
	entered chan struct{}
	gateErr *atomic.Value
	once    sync.Once
}

func (g *gateCheckGitHub) ResolveCommit(ctx context.Context, repo, ref string) (string, error) {
	g.once.Do(func() { close(g.entered) })
	<-ctx.Done()
	// Strip cancellation so critical.Enter actually invokes Gate.Enter().
	_, done, err := critical.Enter(context.WithoutCancel(ctx))
	if done != nil {
		done()
	}
	if err != nil {
		g.gateErr.Store(err)
	}
	return "", err
}

// TestInterruptDisarmsBeforeTUI ensures the CLI signal controller stops before
// the TUI opens so Bubble Tea keeps handling ctrl+c itself.
func TestInterruptDisarmsBeforeTUI(t *testing.T) {
	f := newFixture(t)
	var stopped atomic.Bool
	var stoppedBeforeTUI atomic.Bool
	sigCh := make(chan os.Signal, 2)
	code := cli.Run([]string{"tui"}, cli.Env{
		Stdin:       strings.NewReader(""),
		Stdout:      &bytes.Buffer{},
		Stderr:      &bytes.Buffer{},
		Signals:     sigCh,
		StopSignals: func() { stopped.Store(true) },
		Exit:        func(int) {},
		NewApp:      f.newApp,
		TUI: func(stdout, _ io.Writer) int {
			stoppedBeforeTUI.Store(stopped.Load())
			return 0
		},
	})
	if code != 0 {
		t.Fatalf("tui exit = %d, want 0", code)
	}
	if !stoppedBeforeTUI.Load() {
		t.Error("StopSignals was not called before opening the TUI")
	}
}
