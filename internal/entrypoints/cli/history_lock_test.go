package cli_test

import (
	"os"
	"strings"
	"testing"
)

// The skills lock only names the sites of website skills: history must not
// depend on it.
func TestHistoryWithAnUnreadableLock(t *testing.T) {
	f := newFixture(t)
	f.standard("alpha")
	f.publish("alpha", skillFiles("alpha", "v2"))
	f.ok("check")
	f.ok("updates", "apply", "alpha", "--yes")
	want := f.ok("history").stdout
	if !strings.Contains(want, "alpha") {
		t.Fatalf("history does not list the update:\n%s", want)
	}
	lock := f.home.Path(".agents/.skill-lock.json")
	if err := os.WriteFile(lock, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := f.ok("history").stdout; got != want {
		t.Errorf("history changed with a broken lock:\n%s\nwant:\n%s", got, want)
	}
}
