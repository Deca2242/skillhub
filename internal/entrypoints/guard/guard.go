// Package guard keeps an output that does not answer from holding a program
// that was asked to leave: a paused terminal or a full pipe must never block a
// write of skills, or the exit after a signal. Both entry points use it.
package guard

import (
	"bytes"
	"io"
	"os"
	"sync"
	"time"
)

// Grace is how long a write may stall once the program was asked to leave.
const Grace = 2 * time.Second

// Writer writes to an output until it is released. Before the program is asked
// to leave it blocks as any write does.
type Writer struct {
	w        io.Writer
	stopping <-chan struct{}
	ignore   func(error) bool
	dead     chan struct{}
	once     sync.Once
}

// New returns a Writer over w. Closing stopping bounds every write by Grace.
// The errors ignore accepts are dropped, as is what comes after a release.
func New(w io.Writer, stopping <-chan struct{}, ignore func(error) bool) *Writer {
	return &Writer{w: w, stopping: stopping, ignore: ignore, dead: make(chan struct{})}
}

// Release makes every write, also a blocked one, return at once.
func (g *Writer) Release() { g.once.Do(func() { close(g.dead) }) }

func (g *Writer) Write(p []byte) (int, error) {
	select {
	case <-g.dead:
		return len(p), nil
	default:
	}
	var (
		n    int
		err  error
		done = make(chan struct{})
		c    = bytes.Clone(p) // the write may outlive this call
	)
	go func() {
		defer close(done)
		n, err = g.w.Write(c)
	}()
	select {
	case <-done:
	case <-g.dead:
		return len(p), nil
	case <-g.stopping:
		select {
		case <-done:
		case <-g.dead:
			return len(p), nil
		case <-time.After(Grace):
			g.Release()
			return len(p), nil
		}
	}
	if err != nil && g.ignore(err) {
		return len(p), nil
	}
	return n, err
}

// File is a guarded terminal: whoever needs to know it is one gets its
// descriptor.
type File struct {
	*Writer
	f *os.File
}

// NewFile returns w, which writes to f, as a file.
func NewFile(w *Writer, f *os.File) File { return File{Writer: w, f: f} }

func (g File) Read(p []byte) (int, error) { return g.f.Read(p) }

// Close closes the file.
func (g File) Close() error { return g.f.Close() }

// Fd is the descriptor of the file.
func (g File) Fd() uintptr { return g.f.Fd() }

// Name is the name of the file.
func (g File) Name() string { return g.f.Name() }
