package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// A notification server may read the body as markup, so a skill name cannot
// put a link or a style in it: &, < and > are escaped, once. The terminal and
// the JSON keep the name as it is (S11).
func TestCheckNotificationEscapesMarkupInSkillNames(t *testing.T) {
	const (
		name   = `<a href="evil">R&D &lt;`
		markup = `&lt;a href="evil"&gt;R&amp;D &amp;lt;`
	)
	setup := func(t *testing.T) *fixture {
		f := newFixture(t)
		f.installNamedLock(name, skillFiles("evil", "v1"))
		f.publish(name, skillFiles("evil", "v2"))
		return f
	}
	assertSent := func(t *testing.T, f *fixture) {
		t.Helper()
		sent := f.notifier.Sent()
		if len(sent) != 1 {
			t.Fatalf("sent %d notifications, want 1: %+v", len(sent), sent)
		}
		if want := "Hay actualizaciones nuevas: " + markup + ". Revísalas con «skillhub updates list»."; sent[0].Body != want {
			t.Errorf("body:\n got %q\nwant %q", sent[0].Body, want)
		}
		if sent[0].Title != "skillhub" {
			t.Errorf("title = %q, want skillhub", sent[0].Title)
		}
	}

	t.Run("terminal", func(t *testing.T) {
		f := setup(t)
		out := f.ok("check", "--notify").stdout
		assertSent(t, f)
		if !strings.Contains(out, "lock:"+name) {
			t.Errorf("check does not print the name as it is:\n%s", out)
		}
	})
	t.Run("json", func(t *testing.T) {
		f := setup(t)
		out := f.ok("check", "--notify", "--json").stdout
		assertSent(t, f)
		var got struct {
			Targets []struct {
				Target string `json:"target"`
			} `json:"targets"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("check --json: %v\n%s", err, out)
		}
		if len(got.Targets) != 1 || got.Targets[0].Target != "lock:"+name {
			t.Errorf("targets = %+v, want lock:%s", got.Targets, name)
		}
	})
}
