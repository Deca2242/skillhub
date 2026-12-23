package tui

// The terminal can vanish (SIGHUP) while a write runs, which must not end the
// program early. Its output is guarded (package guard).

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal asks for the window size, which only a terminal has. The mode of
// the file is not enough: /dev/null is a character device too.
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

// hangupInput reports a terminal that stops giving input as a hangup. Bubble
// Tea would otherwise return at once on the read error, cutting a write.
type hangupInput struct {
	*os.File
	hangup func()
	done   <-chan struct{}
}

func (h hangupInput) Read(p []byte) (int, error) {
	n, err := h.File.Read(p)
	if n > 0 || err == nil {
		return n, nil
	}
	h.hangup()
	<-h.done
	return 0, io.EOF
}
