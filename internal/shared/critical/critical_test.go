package critical_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/critical"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

type ctxKey struct{}

type fakeGate struct {
	enters atomic.Int32
	exits  atomic.Int32
	err    error
}

func (g *fakeGate) Enter() (func(), error) {
	g.enters.Add(1)
	if g.err != nil {
		return nil, g.err
	}
	return func() { g.exits.Add(1) }, nil
}

func TestEnterWithoutGateDetachesCancellationAndSetsDefaultTimeout(t *testing.T) {
	base := context.WithValue(t.Context(), ctxKey{}, "keep-me")
	parent, cancel := context.WithCancel(base)
	defer cancel()

	critCtx, done, err := critical.Enter(parent)
	if err != nil {
		t.Fatalf("Enter() error = %v", err)
	}
	if critCtx.Value(ctxKey{}) != "keep-me" {
		t.Errorf("Value() = %v, want %q", critCtx.Value(ctxKey{}), "keep-me")
	}
	deadline, ok := critCtx.Deadline()
	if !ok {
		t.Fatal("critical context has no deadline")
	}
	if remaining := time.Until(deadline); remaining < critical.DefaultTimeout-5*time.Second || remaining > critical.DefaultTimeout+time.Second {
		t.Errorf("remaining deadline = %v, want about %v", remaining, critical.DefaultTimeout)
	}

	cancel()
	if err := critCtx.Err(); err != nil {
		t.Errorf("critical context canceled when parent was canceled: %v", err)
	}

	// done must be idempotent.
	done()
	done()
	if !errors.Is(critCtx.Err(), context.Canceled) {
		t.Errorf("critical context err after done = %v, want context.Canceled", critCtx.Err())
	}
}

func TestEnterWithGateTracksLifecycleAndIsIdempotent(t *testing.T) {
	g := &fakeGate{}
	parent, cancel := context.WithCancel(critical.With(t.Context(), g))
	defer cancel()

	critCtx, done, err := critical.Enter(parent)
	if err != nil {
		t.Fatalf("Enter() error = %v", err)
	}
	if g.enters.Load() != 1 || g.exits.Load() != 0 {
		t.Fatalf("gate counts = enter:%d exit:%d, want 1:0", g.enters.Load(), g.exits.Load())
	}

	cancel()
	if err := critCtx.Err(); err != nil {
		t.Fatalf("critical context canceled by parent: %v", err)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			done()
		}()
	}
	wg.Wait()

	if g.exits.Load() != 1 {
		t.Errorf("gate exit count = %d, want 1", g.exits.Load())
	}
}

func TestEnterOnAlreadyCanceledContextDoesNotEnterGate(t *testing.T) {
	for _, tt := range []struct {
		name string
		ctx  func() context.Context
		want error
	}{
		{
			name: "canceled",
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				return ctx
			},
			want: context.Canceled,
		},
		{
			name: "deadline exceeded",
			ctx: func() context.Context {
				ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				defer cancel()
				return ctx
			},
			want: context.DeadlineExceeded,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := &fakeGate{}
			_, done, err := critical.Enter(critical.With(tt.ctx(), g))
			if !errors.Is(err, tt.want) {
				t.Fatalf("Enter() error = %v, want %v", err, tt.want)
			}
			if done != nil {
				t.Errorf("Enter() returned non-nil done on error")
			}
			if g.enters.Load() != 0 {
				t.Errorf("gate.Enter called %d times on already-canceled context, want 0", g.enters.Load())
			}
		})
	}
}

func TestEnterRefusesWhenGateDenies(t *testing.T) {
	sentinel := errors.New("shutdown requested")
	g := &fakeGate{err: sentinel}
	_, done, err := critical.Enter(critical.With(t.Context(), g))
	if !errors.Is(err, sentinel) || !errors.Is(err, critical.ErrRefused) {
		t.Fatalf("Enter() error = %v, want wrapping ErrRefused and %v", err, sentinel)
	}
	if done != nil {
		t.Errorf("Enter() returned non-nil done when gate refused")
	}
}

func TestEnterHonorsAnOverriddenTimeout(t *testing.T) {
	parent := critical.WithTimeout(t.Context(), 30*time.Millisecond)
	critCtx, done, err := critical.Enter(parent)
	if err != nil {
		t.Fatalf("Enter() error = %v", err)
	}
	defer done()

	<-critCtx.Done()
	if !errors.Is(critCtx.Err(), context.DeadlineExceeded) {
		t.Fatalf("critCtx.Err() = %v, want DeadlineExceeded", critCtx.Err())
	}
}
