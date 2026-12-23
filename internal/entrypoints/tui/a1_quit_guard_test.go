package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestA1QuitWaitsForWriteResult(t *testing.T) {
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	q := tea.KeyPressMsg{Code: 'q'}
	const waitMessage = "Hay una operación en curso; espera a que termine para salir."

	for _, tt := range []struct {
		name     string
		keys     []tea.KeyPressMsg
		recover  bool
		quit     tea.KeyPressMsg
		lockErr  error
		wantSkip bool
	}{
		{
			name:    "ctrl-c during apply",
			keys:    []tea.KeyPressMsg{{Code: '2'}, {Code: 'a'}, {Code: tea.KeyEnter}},
			quit:    ctrlC,
			lockErr: errors.New("test apply lock failure"),
		},
		{
			name:     "q during journal write",
			keys:     []tea.KeyPressMsg{{Code: '2'}, {Code: 'o'}},
			quit:     q,
			wantSkip: true,
		},
		{
			name:    "q during recovery",
			keys:    []tea.KeyPressMsg{{Code: 'r'}},
			recover: true,
			quit:    q,
			lockErr: context.Canceled,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, state := newA1QuitModel(t, tt.recover, tt.lockErr)
			var cmd tea.Cmd
			for _, key := range tt.keys {
				_, cmd = m.Update(key)
				if key.Code == 'a' && cmd != nil {
					// Wait for the read-only capabilities load so enter can confirm apply.
					var deliver func(tea.Cmd)
					deliver = func(c tea.Cmd) {
						if c == nil {
							return
						}
						switch msg := c().(type) {
						case tea.BatchMsg:
							for _, sub := range msg {
								deliver(sub)
							}
						case diffLoadedMsg:
							_, _ = m.Update(msg)
						}
					}
					deliver(cmd)
					cmd = nil
				}
			}
			ctx, finish := startA1Operation(t, cmd, state)

			_, quit := m.Update(tt.quit)
			if quit != nil {
				t.Errorf("%s during write returned %T; want no command", tt.quit, quit())
			}
			if err := ctx.Err(); err != nil {
				t.Errorf("write context after %s: %v", tt.quit, err)
			}
			if view := ansi.Strip(m.View().Content); !strings.Contains(view, waitMessage) {
				t.Errorf("view after %s lacks %q:\n%s", tt.quit, waitMessage, view)
			}

			m.Update(finish())
			if tt.wantSkip {
				journal, err := state.Journal()
				if err != nil || len(journal) != 1 || journal[0].Action != domain.ActionSkipped {
					t.Errorf("journal after skip = %+v, %v; want one skipped entry", journal, err)
				}
			}
			_, quit = m.Update(ctrlC)
			assertA1Quit(t, quit)
		})
	}
}

func TestA1QuitCancelsReadOnlyCheck(t *testing.T) {
	m, state := newA1QuitModel(t, false, context.Canceled)
	_, check := m.Update(tea.KeyPressMsg{Code: 'r'})
	ctx, _ := startA1Operation(t, check, state)

	_, quit := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	assertA1Quit(t, quit)
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Errorf("read context after ctrl+c = %v; want context.Canceled", ctx.Err())
	}
}

// a1StateGate lets Update handle a quit key while a command is still running.
type a1StateGate struct {
	*fakes.StateStore
	started chan context.Context
	release chan struct{}
	lockErr error
}

func (s *a1StateGate) Lock(ctx context.Context) (func() error, error) {
	s.started <- ctx
	<-s.release
	if s.lockErr != nil {
		return nil, s.lockErr
	}
	return s.StateStore.Lock(ctx)
}

func newA1QuitModel(t *testing.T, recover bool, lockErr error) (*Model, *a1StateGate) {
	t.Helper()
	candidate := domain.UpdateCandidate{ID: "candidate", Target: "lock:alpha", ToSHA: "new", State: domain.CandidatePending}
	state := &a1StateGate{
		StateStore: fakes.NewStateStore(),
		started:    make(chan context.Context, 1),
		release:    make(chan struct{}),
		lockErr:    lockErr,
	}
	if err := state.Save(domain.PersistedState{Candidates: []domain.UpdateCandidate{candidate}}); err != nil {
		t.Fatal(err)
	}
	paths := testsupport.NewHome(t).Paths()
	a, err := app.New(app.Deps{
		Paths:      paths,
		Files:      fsadapter.NewFileOps(paths.Guard()),
		Dirs:       fsadapter.NewScanner(paths.Guard()),
		Lock:       fakes.NewSkillsLockStore(),
		State:      state,
		Settings:   fakes.NewSettingsStore(),
		GitHub:     fakes.NewGitHub(),
		Git:        fakes.NewGit(),
		Notifier:   fakes.NewNotifier(),
		Background: fakes.NewBackgroundService(),
		Clock:      fakes.NewClock(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(a)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(dataLoadedMsg{candidates: []domain.UpdateCandidate{candidate}, hasOp: recover})
	return m, state
}

func startA1Operation(t *testing.T, cmd tea.Cmd, state *a1StateGate) (context.Context, func() tea.Msg) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected an operation command")
	}
	// Update batches the operation with the first spinner tick when going busy.
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("expected an operation and spinner tick; got %v", batch)
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- batch[0]() }()
	finish := sync.OnceValue(func() tea.Msg {
		close(state.release)
		select {
		case result := <-done:
			return result
		case <-time.After(3 * time.Second):
			t.Error("operation did not finish")
			return nil
		}
	})
	t.Cleanup(func() { finish() })
	select {
	case ctx := <-state.started:
		return ctx, finish
	case result := <-done:
		done <- result
		t.Fatalf("operation returned %T without reaching the state lock", result)
	case <-time.After(3 * time.Second):
		t.Fatal("operation did not reach the state lock")
	}
	return nil, nil
}

func assertA1Quit(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a quit command; got nil")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Fatalf("quit command returned %T; want tea.QuitMsg", msg)
	}
}
