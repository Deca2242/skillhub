// Package critical marks work that must finish or roll back instead of
// stopping halfway on caller cancellation. It gives that work a detached
// context with a bounded total timeout and notifies an optional Gate so
// signal handlers know when a critical section is running.
package critical

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultTimeout bounds how long a critical section may run.
const DefaultTimeout = 3 * time.Minute

// ErrRefused wraps the error returned by a Gate that denies entering a new
// critical section (for example because shutdown was already requested).
var ErrRefused = errors.New("critical section refused")

// Gate lets a signal handler observe critical sections and refuse new ones
// once stopping has been requested.
type Gate interface {
	Enter() (done func(), err error)
}

type gateKey struct{}
type timeoutKey struct{}

// With returns a derived context that carries gate for subsequent Enter calls.
func With(ctx context.Context, gate Gate) context.Context {
	return context.WithValue(ctx, gateKey{}, gate)
}

// WithTimeout returns a derived context whose Enter calls use d instead of
// DefaultTimeout. Non-positive durations are ignored. Intended for tests.
func WithTimeout(ctx context.Context, d time.Duration) context.Context {
	if d <= 0 {
		return ctx
	}
	return context.WithValue(ctx, timeoutKey{}, d)
}

// Enter starts a critical section unless ctx is already done or its Gate
// refuses. The returned context preserves ctx's values, ignores cancellation
// and deadlines from ctx, and carries a fresh timeout (DefaultTimeout unless
// overridden with WithTimeout). The returned done function is idempotent and
// safe for concurrent calls.
func Enter(ctx context.Context) (context.Context, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var gateDone func()
	if gate, ok := ctx.Value(gateKey{}).(Gate); ok && gate != nil {
		var err error
		gateDone, err = gate.Enter()
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrRefused, err)
		}
	}
	d := DefaultTimeout
	if override, ok := ctx.Value(timeoutKey{}).(time.Duration); ok && override > 0 {
		d = override
	}
	critCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d)
	var once sync.Once
	done := func() {
		once.Do(func() {
			cancel()
			if gateDone != nil {
				gateDone()
			}
		})
	}
	return critCtx, done, nil
}
