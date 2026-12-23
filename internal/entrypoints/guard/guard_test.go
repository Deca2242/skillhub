package guard_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/guard"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

type stuck chan struct{}

func (s stuck) Write(p []byte) (int, error) { <-s; return len(p), nil }

type failing struct{ err error }

func (f failing) Write([]byte) (int, error) { return 0, f.err }

func none(error) bool { return false }

func TestWriter(t *testing.T) {
	t.Run("passes writes and errors through", func(t *testing.T) {
		var b strings.Builder
		n, err := guard.New(&b, nil, none).Write([]byte("abc"))
		if n != 3 || err != nil || b.String() != "abc" {
			t.Errorf("Write = %d, %v, %q", n, err, b.String())
		}
		lost := errors.New("lost")
		if _, err := guard.New(failing{lost}, nil, none).Write([]byte("x")); !errors.Is(err, lost) {
			t.Errorf("error = %v, want it reported", err)
		}
	})
	t.Run("drops the errors it is told to", func(t *testing.T) {
		g := guard.New(failing{errors.New("gone")}, nil, func(error) bool { return true })
		if n, err := g.Write([]byte("xy")); n != 2 || err != nil {
			t.Errorf("Write = %d, %v", n, err)
		}
	})
	t.Run("stops waiting for a blocked output once asked to leave", func(t *testing.T) {
		release := make(stuck)
		defer close(release)
		stopping := make(chan struct{})
		g := guard.New(release, stopping, none)
		close(stopping)
		for range 2 { // the second one finds it released
			if n, err := g.Write([]byte("x")); n != 1 || err != nil {
				t.Errorf("Write = %d, %v", n, err)
			}
		}
	})
}
