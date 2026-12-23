package tui_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/shared/critical"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/updates"
)

// driver runs a model's commands the way Bubble Tea does, so that a command
// can stay blocked while keys and signals reach the model.
type driver struct {
	t       *testing.T
	m       *tui.Model
	msgs    chan tea.Msg
	pending int
	quit    bool
}

func drive(t *testing.T, a *app.App) *driver {
	t.Helper()
	d := &driver{t: t, m: tui.NewModel(a), msgs: make(chan tea.Msg, 64)}
	d.m.HandleSignalsForTest()
	d.update(tea.WindowSizeMsg{Width: 100, Height: 40})
	d.run(d.m.Init())
	d.settle()
	return d
}

func (d *driver) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	d.pending++
	go func() { d.msgs <- cmd() }()
}

func (d *driver) update(msg tea.Msg) {
	_, cmd := d.m.Update(msg)
	d.run(cmd)
}

func (d *driver) handle(msg tea.Msg) {
	if isCursor(msg) {
		// The cursor of a text input blinks for ever: it runs, as in Bubble
		// Tea, but nobody waits for it.
		_, cmd := d.m.Update(msg)
		d.background(cmd)
		return
	}
	d.pending--
	switch msg := msg.(type) {
	case nil, spinner.TickMsg: // a tick re-arms itself for ever
	case tea.BatchMsg:
		for _, c := range msg {
			d.run(c)
		}
	case tea.QuitMsg:
		d.quit = true
	default:
		d.update(msg)
	}
}

func (d *driver) background(cmd tea.Cmd) {
	if cmd != nil {
		go func() { d.msgs <- cmd() }()
	}
}

// isCursor tells a blink of a text input, tracked or not.
func isCursor(msg tea.Msg) bool {
	if msg == nil {
		return false
	}
	v := reflect.ValueOf(msg)
	if v.Type().Name() == "jobMsg" {
		v = v.Field(0).Elem()
	}
	return strings.HasSuffix(v.Type().PkgPath(), "/cursor")
}

// typing types into a text input, running its cursor as Bubble Tea does.
func (d *driver) typing(s string) {
	for _, r := range s {
		_, cmd := d.m.Update(keyMsg(string(r)))
		d.background(cmd)
	}
}

// until handles results until done says so.
func (d *driver) until(what string, done func() bool) {
	d.t.Helper()
	deadline := time.After(20 * time.Second)
	for !done() {
		select {
		case msg := <-d.msgs:
			d.handle(msg)
		case <-time.After(5 * time.Millisecond):
		case <-deadline:
			d.t.Fatalf("timed out waiting for %s; screen:\n%s", what, screen(d.m))
		}
	}
}

func (d *driver) settle() {
	d.t.Helper()
	d.until("the commands to end", func() bool { return d.pending == 0 || d.quit })
}

func (d *driver) key(keys ...string) {
	d.t.Helper()
	for _, k := range keys {
		_, cmd := d.m.Update(keyMsg(k))
		d.run(cmd)
		d.settle()
	}
}

// start presses the key that starts a slow command and waits for it to block.
func (d *driver) start(key string, g *gate) {
	d.t.Helper()
	_, cmd := d.m.Update(keyMsg(key))
	d.run(cmd)
	d.until("the command to block", g.blocked)
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

func (d *driver) signal(sig os.Signal) { d.run(d.m.SignalForTest(sig)) }

// leaves waits for the program to quit and checks its exit code.
func (d *driver) leaves(code int) {
	d.t.Helper()
	d.until("the quit", func() bool { return d.quit })
	if got := d.m.ExitCodeForTest(); got != code {
		d.t.Errorf("exit code = %d, want %d", got, code)
	}
}

// gate blocks the first caller until it is opened.
type gate struct {
	once, opened sync.Once
	reached      chan struct{}
	release      chan struct{}
}

func newGate(t *testing.T) *gate {
	g := &gate{reached: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(g.open)
	return g
}

func (g *gate) open() { g.opened.Do(func() { close(g.release) }) }

func (g *gate) blocked() bool {
	select {
	case <-g.reached:
		return true
	default:
		return false
	}
}

func (g *gate) pass(ctx context.Context) error {
	first := false
	g.once.Do(func() { first = true })
	if !first {
		return nil
	}
	close(g.reached)
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// slowState blocks one step of a write: the first RecordOperation of an apply
// or an undo, or the first ClearOperation of a recover.
type slowState struct {
	ports.StateStore
	record, clear *gate
	// dies makes the blocked step fail once released, as if the process had
	// ended there.
	dies *atomic.Bool
}

func (s slowState) RecordOperation(op domain.Operation) error {
	if s.record != nil {
		_ = s.record.pass(context.Background())
	}
	return s.StateStore.RecordOperation(op)
}

func (s slowState) ClearOperation() error {
	if s.clear != nil {
		_ = s.clear.pass(context.Background())
		if s.dies != nil && s.dies.Swap(false) {
			return errors.New("the process ended here")
		}
	}
	return s.StateStore.ClearOperation()
}

// slowGitHub blocks the first tree read; stubborn ignores cancellation.
type slowGitHub struct {
	ports.GitHubPort
	gate     *gate
	stubborn bool
}

func (s slowGitHub) DefaultBranch(ctx context.Context, repo string) (string, error) {
	wait := ctx
	if s.stubborn {
		wait = context.Background()
	}
	if err := s.gate.pass(wait); err != nil {
		return "", err
	}
	return s.GitHubPort.DefaultBranch(context.WithoutCancel(ctx), repo)
}

// updatable is a fixture whose skills have a newer version upstream.
func updatable(t *testing.T, names ...string) *fixture {
	t.Helper()
	f := newFixture(t)
	v1 := map[string]map[string]string{}
	for _, n := range names {
		v1[n] = map[string]string{"SKILL.md": skillDoc(n, "v1")}
		f.publish(n, v1[n])
	}
	f.installLock(names, v1)
	for _, n := range names {
		f.publish(n, map[string]string{"SKILL.md": skillDoc(n, "v2")})
	}
	if _, err := f.newApp().Check(context.Background(), app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	return f
}

func skillDoc(name, v string) string {
	return "---\nname: " + name + "\ndescription: " + name + "\n---\n" + v + "\n"
}

func (f *fixture) slowApp(g slowState) *app.App {
	return f.newAppWithDeps(func(d *app.Deps) {
		g.StateStore = d.State
		d.State = g
	})
}

func (f *fixture) installed(name string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.home.Paths().StoreDir(), name, "SKILL.md"))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

// clean checks that nothing is pending or staged.
func clean(t *testing.T, a *app.App, stagingDir string) {
	t.Helper()
	snap, err := a.LoadDashboard(context.Background())
	if err != nil || snap.HasOp || snap.ManagedPending {
		t.Errorf("pending operation = %v/%v, %v", snap.HasOp, snap.ManagedPending, err)
	}
	if stagingDir == "" {
		return
	}
	if entries, err := os.ReadDir(stagingDir); err == nil && len(entries) > 0 {
		t.Errorf("staging left behind: %v", entries)
	}
}

func TestSignalWithoutWorkQuitsAtOnce(t *testing.T) {
	for _, tt := range []struct {
		sig  syscall.Signal
		code int
	}{{syscall.SIGTERM, 143}, {syscall.SIGHUP, 129}, {syscall.SIGINT, 130}} {
		t.Run(tt.sig.String(), func(t *testing.T) {
			d := drive(t, updatable(t, "alpha").newApp())
			d.signal(tt.sig)
			d.leaves(tt.code)
		})
	}
}

func TestSignalWhilePreparingAnInstallLeavesNothingStaged(t *testing.T) {
	for _, stubborn := range []bool{false, true} {
		t.Run(fmt.Sprintf("ignores cancel %v", stubborn), func(t *testing.T) {
			mc := newMachine(t)
			mc.publishTool()
			g := newGate(t)
			mc.deps = func(dp *app.Deps) { dp.GitHub = slowGitHub{GitHubPort: dp.GitHub, gate: g, stubborn: stubborn} }
			a := mc.newApp()
			d := drive(t, a)
			d.key("3", "enter")
			d.typing("acme/tools")
			d.start("enter", g)
			d.signal(syscall.SIGTERM)
			if stubborn {
				if d.quit {
					t.Fatal("quit while a preparation still runs")
				}
				g.open()
			}
			d.leaves(143)
			clean(t, a, mc.p.StagingDir())
		})
	}
}

func TestSignalWhileReviewingAnInstallDiscardsIt(t *testing.T) {
	mc := newMachine(t)
	mc.publishTool()
	a := mc.newApp()
	d := drive(t, a)
	d.key("3", "enter")
	d.typing("acme/tools")
	d.key("enter")
	if !mc.staged() {
		t.Fatalf("nothing staged; screen:\n%s", screen(d.m))
	}
	d.signal(syscall.SIGHUP)
	d.leaves(129)
	clean(t, a, mc.p.StagingDir())
}

func TestSignalWhilePreparingABatchLeavesNothingStaged(t *testing.T) {
	mc := newMachine(t)
	path := publishOther(mc, "lk01", "lk02").write(3)
	g := newGate(t)
	armed := false
	mc.deps = func(dp *app.Deps) {
		if armed {
			dp.GitHub = slowGitHub{GitHubPort: dp.GitHub, gate: g}
		}
	}
	armed = true
	a := mc.newApp()
	d := drive(t, a)
	d.key("3", "enter")
	d.typing(path)
	d.key("enter")
	_, cmd := d.m.Update(keyMsg("enter"))
	d.run(cmd)
	d.until("the preparation", func() bool { return g.blocked() })
	d.signal(syscall.SIGTERM)
	d.leaves(143)
	clean(t, a, mc.p.StagingDir())
}

// writing starts each kind of write and blocks it.
func writing(t *testing.T) map[string]func() (*driver, *gate, func()) {
	return map[string]func() (*driver, *gate, func()){
		"apply": func() (*driver, *gate, func()) {
			f := updatable(t, "alpha")
			g := newGate(t)
			a := f.slowApp(slowState{record: g})
			d := drive(t, a)
			d.key("2", "a")
			d.start("enter", g)
			return d, g, func() {
				if got := f.installed("alpha"); got != skillDoc("alpha", "v2") {
					t.Errorf("alpha = %q, want the update", got)
				}
				clean(t, a, "")
			}
		},
		"undo": func() (*driver, *gate, func()) {
			f := updatable(t, "alpha")
			first := drive(t, f.newApp())
			first.key("2", "a", "enter")
			g := newGate(t)
			a := f.slowApp(slowState{record: g})
			d := drive(t, a)
			d.key("h")
			d.start("u", g)
			return d, g, func() {
				if got := f.installed("alpha"); got != skillDoc("alpha", "v1") {
					t.Errorf("alpha = %q, want the undo", got)
				}
				clean(t, a, "")
			}
		},
		"recover": func() (*driver, *gate, func()) {
			f := updatable(t, "alpha")
			g := newGate(t)
			interrupt(t, f)
			a := f.slowApp(slowState{clear: g})
			d := drive(t, a)
			d.start("r", g)
			return d, g, func() { clean(t, a, "") }
		},
	}
}

func TestSignalDuringAWriteWaitsForIt(t *testing.T) {
	for name, start := range writing(t) {
		t.Run(name, func(t *testing.T) {
			d, g, check := start()
			d.signal(syscall.SIGTERM)
			d.signal(syscall.SIGHUP) // a second one shortens nothing
			if d.quit {
				t.Fatal("quit while the write runs")
			}
			if got := screen(d.m); !strings.Contains(got, text.CLIMsgFinishingChange[1:]) {
				t.Errorf("the screen does not say it is finishing:\n%s", got)
			}
			// No key starts another write, and none quits.
			for _, k := range []string{"r", "enter", "u", "t", "q", "ctrl+c"} {
				if _, cmd := d.m.Update(keyMsg(k)); cmd != nil {
					t.Errorf("%s returned a command", k)
				}
			}
			g.open()
			d.leaves(0) // the only write ended well, as in the CLI
			check()
		})
	}
}

func TestSignalDuringApplyAllStartsNoOtherUpdate(t *testing.T) {
	names := []string{"alpha", "beta", "gamma"}
	f := updatable(t, names...)
	g := newGate(t)
	a := f.slowApp(slowState{record: g})
	d := drive(t, a)
	d.key("2", "t")
	d.start("enter", g)
	d.signal(syscall.SIGTERM)
	g.open()
	d.leaves(143)
	applied := 0
	for _, n := range names {
		if f.installed(n) == skillDoc(n, "v2") {
			applied++
		}
	}
	cands, err := a.Candidates()
	if err != nil {
		t.Fatal(err)
	}
	pending := 0
	for _, c := range cands {
		if c.State == domain.CandidatePending {
			pending++
		}
	}
	if applied != 1 || pending != 2 {
		t.Errorf("applied %d, pending %d; want 1 and 2", applied, pending)
	}
	clean(t, a, "")
}

// interrupt leaves an undo of an applied update half declared.
func interrupt(t *testing.T, f *fixture) {
	t.Helper()
	a := f.newApp()
	cand, err := a.CandidateFor("lock:alpha")
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Apply(context.Background(), updates.Approval{CandidateID: cand.ID, ToSHA: cand.ToSHA})
	if err != nil {
		t.Fatal(err)
	}
	if err := statefile.New(f.home.Paths()).RecordOperation(domain.Operation{
		ID: "op-int", Kind: domain.OperationUndo, Target: "lock:alpha",
		RestoreSnapshotID: res.SnapshotID, StartedAt: t0,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSignalDuringAWriteThatFailsReportsTheFailure(t *testing.T) {
	f := updatable(t, "alpha")
	interrupt(t, f)
	g := newGate(t)
	var dies atomic.Bool
	dies.Store(true)
	d := drive(t, f.slowApp(slowState{clear: g, dies: &dies}))
	d.start("r", g)
	d.signal(syscall.SIGTERM)
	g.open()
	d.leaves(2)
}

// The write may spend all the time critical gives it and only then roll back,
// which the wait for the exit must not cut.
func TestSignalWaitCoversAWriteAndItsRollback(t *testing.T) {
	if got := tui.WriteWaitForTest(); got < 2*critical.DefaultTimeout {
		t.Errorf("write wait = %s, want at least %s", got, 2*critical.DefaultTimeout)
	}
}
