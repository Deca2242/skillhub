package testsupport

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// curlShimScript records one call (arguments, environment and stdin) in its
// own numbered directory, marked done once complete, and answers with what the test configured. It never
// reaches the network: it is a shell script that only reads and writes files
// under the shim's directory. Argument: the quoted shim directory.
const curlShimScript = `#!/bin/sh
d=%[1]s
mkdir -p "$d/calls"
n=1
while ! mkdir "$d/calls/$n" 2>/dev/null; do n=$((n+1)); done
c="$d/calls/$n"
for a in "$@"; do printf '%%s\0' "$a"; done > "$c/args"
env -0 > "$c/env" 2>/dev/null || env > "$c/env"
cat > "$c/stdin"
: > "$c/done"
if [ -f "$d/delay" ]; then sleep "$(cat "$d/delay")" >/dev/null 2>&1 </dev/null; fi
if [ -f "$d/stderr" ]; then cat "$d/stderr" >&2; fi
if [ -f "$d/stdout" ]; then cat "$d/stdout"; fi
if [ -f "$d/exit" ]; then exit "$(cat "$d/exit")"; fi
exit 0
`

// CurlCall is one call the curl shim received.
type CurlCall struct {
	Args  []string
	Env   []string
	Stdin []byte
}

// CurlShim is a recording stand-in for curl, for the adapters that speak HTTP
// through it (docs/design-v3.md section 8). NewCurlShim puts it first on PATH
// for one test, ahead of the shim Main installs that blocks the real curl, so
// a process started through proc reaches it instead of the network. It keeps
// every call's arguments, environment and stdin, and answers with the body,
// HTTP status, exit code and delay the test configured.
type CurlShim struct {
	tb  testing.TB
	dir string
}

// NewCurlShim installs the shim for tb. It answers 200 with an empty body
// until Respond says otherwise. Tests that use it cannot run in parallel: it
// changes PATH for the test.
func NewCurlShim(tb testing.TB) *CurlShim {
	tb.Helper()
	root := tb.TempDir()
	bin := filepath.Join(root, "bin")
	dir := filepath.Join(root, "curl")
	for _, d := range []string{bin, dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			tb.Fatalf("curl shim: %v", err)
		}
	}
	script := fmt.Sprintf(curlShimScript, shellQuote(dir))
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(script), 0o755); err != nil {
		tb.Fatalf("curl shim: %v", err)
	}
	tb.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := &CurlShim{tb: tb, dir: dir}
	s.Respond(200, "")
	return s
}

// Dir is where the shim keeps the calls and its configuration. It holds what
// curl received on stdin, the key included, so a test that looks for a secret
// on disk must leave it out.
func (s *CurlShim) Dir() string { return s.dir }

// Respond makes every later call print body followed by a newline and status,
// the way curl prints it with --write-out "\n%{http_code}", and exit 0.
func (s *CurlShim) Respond(status int, body string) {
	s.tb.Helper()
	s.write("stdout", body+"\n"+strconv.Itoa(status))
	s.write("exit", "0")
}

// RespondRaw makes every later call print out exactly, and exit 0.
func (s *CurlShim) RespondRaw(out string) {
	s.tb.Helper()
	s.write("stdout", out)
	s.write("exit", "0")
}

// Fail makes every later call print stderr and exit with code, as curl does
// when it cannot complete the transfer.
func (s *CurlShim) Fail(code int, stderr string) {
	s.tb.Helper()
	s.write("stdout", "")
	s.write("stderr", stderr)
	s.write("exit", strconv.Itoa(code))
}

// Delay makes every later call wait d before it answers.
func (s *CurlShim) Delay(d time.Duration) {
	s.tb.Helper()
	s.write("delay", strconv.FormatFloat(d.Seconds(), 'f', 3, 64))
}

func (s *CurlShim) write(name, content string) {
	s.tb.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(content), 0o644); err != nil {
		s.tb.Fatalf("curl shim: %v", err)
	}
}

// Calls returns every call the shim received, in order.
func (s *CurlShim) Calls() []CurlCall {
	s.tb.Helper()
	entries, err := os.ReadDir(filepath.Join(s.dir, "calls"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		s.tb.Fatalf("curl shim: %v", err)
	}
	nums := make([]int, 0, len(entries))
	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		// A call is counted once it has recorded everything: one still
		// writing, or killed while writing (a cancel), has no done file.
		if _, err := os.Stat(filepath.Join(s.dir, "calls", e.Name(), "done")); err == nil {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	out := make([]CurlCall, 0, len(nums))
	for _, n := range nums {
		c := filepath.Join(s.dir, "calls", strconv.Itoa(n))
		out = append(out, CurlCall{
			Args:  splitNUL(s.read(filepath.Join(c, "args"))),
			Env:   splitNUL(s.read(filepath.Join(c, "env"))),
			Stdin: s.read(filepath.Join(c, "stdin")),
		})
	}
	return out
}

func (s *CurlShim) read(path string) []byte {
	s.tb.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		s.tb.Fatalf("curl shim: %v", err)
	}
	return data
}

func splitNUL(data []byte) []string {
	data = bytes.TrimSuffix(data, []byte{0})
	if len(data) == 0 {
		return nil
	}
	return strings.Split(string(data), "\x00")
}

// secretEnvName is the only shape of variable SetSecretEnv sets, so it cannot
// be used to change HOME, PATH, TMPDIR or any variable the harness controls.
var secretEnvName = regexp.MustCompile(`^SKILLHUB_TEST_[A-Z0-9_]+$`)

// SetSecretEnv sets, for this test, a variable that holds a secret the code
// under test reads from the environment, such as an API key. Only names that
// start with SKILLHUB_TEST_ are accepted.
func (s *CurlShim) SetSecretEnv(name, value string) {
	s.tb.Helper()
	if !secretEnvName.MatchString(name) {
		s.tb.Fatalf("curl shim: %q is not a SKILLHUB_TEST_ variable", name)
	}
	s.tb.Setenv(name, value)
}

// LookupEnv is os.LookupEnv, for tests that hand the code under test the
// way it reads its secret: the tests themselves may not read the environment
// (internal/arch).
func (s *CurlShim) LookupEnv(name string) (string, bool) { return os.LookupEnv(name) }
