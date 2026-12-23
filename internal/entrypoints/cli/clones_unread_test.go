package cli_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

var (
	unreadCloneV1 = map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha-clone\ndescription: v1\n---\none\n",
	}
	unreadCloneV2 = map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha-clone\ndescription: v2\n---\ntwo\n",
	}
)

func addReadableClone(t *testing.T, f *fixture) string {
	t.Helper()
	const cloneRepo = "acme/clone"
	f.gh.AddRepo(cloneRepo, "main")
	up := filepath.Join(t.TempDir(), "clone-upstream")
	writeTree(t, up, unreadCloneV1)
	c1 := f.gh.Commit(t, cloneRepo, "main", up)
	t1 := mustHash(t, up)
	if err := os.RemoveAll(up); err != nil {
		t.Fatal(err)
	}
	writeTree(t, up, unreadCloneV2)
	c2 := f.gh.Commit(t, cloneRepo, "main", up)
	t2 := mustHash(t, up)

	root := f.home.Path(".claude/skills/clone")
	writeTree(t, root, unreadCloneV1)
	f.home.WriteFile(".claude/skills/clone/.git/HEAD", "ref: refs/heads/main\n")
	c := f.git.AddClone(root, ports.CloneStatus{
		Remote: "git@github.com:acme/clone.git", Branch: "main", Upstream: "origin/main", Head: c1, Clean: true,
	})
	c.AddCommit(c1, "", t1)
	c.AddCommit("origin/main", c1, t1)
	c.AddRemoteCommit(c2, c1, t2)
	return "git:.claude/skills/clone"
}

func mustHash(t *testing.T, dir string) string {
	t.Helper()
	tr, err := treehash.Dir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return tr.SHA
}

func makeUnreadableClone(t *testing.T, f *fixture, rel string) (string, func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	dir := f.home.Path(rel)
	writeTree(t, dir, map[string]string{
		"SKILL.md": "---\nname: hidden-clone\ndescription: hidden\n---\n",
	})
	f.home.WriteFile(filepath.Join(rel, ".git/HEAD"), "ref: refs/heads/main\n")
	return dir, func() { _ = os.Chmod(dir, 0o755) }
}

func TestCheckReportsUnreadableClone(t *testing.T) {
	langs := []struct {
		lang      string
		wantWarn  string
		wantNote  string
		wantAvail string
	}{
		{"es", "No se pudo leer ", "Se muestra lo que sí se leyó.", "actualización disponible"},
		{"en", "Could not read ", "What could be read is shown.", "update available"},
	}
	cases := []struct {
		name     string
		readable bool
	}{
		{"only unreadable clone", false},
		{"with a readable clone", true},
	}

	for _, l := range langs {
		for _, tc := range cases {
			t.Run(l.lang+"/"+tc.name, func(t *testing.T) {
				inLanguage(l.lang, func() {
					f := newFixture(t)
					cloneTgt := ""
					if tc.readable {
						cloneTgt = addReadableClone(t, f)
					}
					badDir, unlock := makeUnreadableClone(t, f, ".claude/skills/bad-clone")
					stStore := settings.New(f.home.Paths())
					st, err := stStore.Load()
					if err != nil {
						t.Fatal(err)
					}
					st.Notifications = true
					if err := stStore.Save(st); err != nil {
						t.Fatal(err)
					}
					before := f.homeTree()
					if err := os.Chmod(badDir, 0); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(unlock)

					// Human output.
					r := f.run(nil, "check")
					if r.code != 0 {
						t.Fatalf("check exit = %d, want 0\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
					}
					if !strings.Contains(r.stderr, l.wantWarn+badDir) {
						t.Errorf("check stderr = %q, want %q", r.stderr, l.wantWarn+badDir)
					}
					if !strings.Contains(r.stderr, l.wantNote) {
						t.Errorf("check stderr = %q, want note %q", r.stderr, l.wantNote)
					}
					if tc.readable {
						if !strings.Contains(r.stdout, cloneTgt) || !strings.Contains(r.stdout, l.wantAvail) {
							t.Errorf("check stdout = %q, want %s %s", r.stdout, cloneTgt, l.wantAvail)
						}
					}

					// JSON output adds unread without altering existing fields.
					rj := f.run(nil, "check", "--json")
					if rj.code != 0 {
						t.Fatalf("check --json exit = %d, want 0\nstderr: %s", rj.code, rj.stderr)
					}
					if !strings.Contains(rj.stderr, l.wantWarn+badDir) {
						t.Errorf("check --json stderr = %q, want %q", rj.stderr, l.wantWarn+badDir)
					}
					var raw map[string]any
					if err := json.Unmarshal([]byte(rj.stdout), &raw); err != nil {
						t.Fatalf("check --json invalid: %v\n%s", err, rj.stdout)
					}
					for _, key := range []string{"ran", "failed", "notified", "targets", "new_candidates", "pending", "unread"} {
						if _, ok := raw[key]; !ok {
							t.Errorf("check --json missing key %q: %s", key, rj.stdout)
						}
					}
					var parsed struct {
						Ran    bool `json:"ran"`
						Failed bool `json:"failed"`
						Unread []struct {
							Path     string `json:"path"`
							Vanished bool   `json:"vanished"`
							Cause    string `json:"cause"`
						} `json:"unread"`
					}
					if err := json.Unmarshal([]byte(rj.stdout), &parsed); err != nil {
						t.Fatalf("check --json decode: %v", err)
					}
					if !parsed.Ran || parsed.Failed {
						t.Errorf("check --json ran/failed = %v/%v, want true/false", parsed.Ran, parsed.Failed)
					}
					if !slices.ContainsFunc(parsed.Unread, func(u struct {
						Path     string `json:"path"`
						Vanished bool   `json:"vanished"`
						Cause    string `json:"cause"`
					}) bool {
						return u.Path == badDir
					}) {
						t.Errorf("check --json unread = %+v, want %s", parsed.Unread, badDir)
					}

					// Background check with --if-due --notify must not notify for the
					// unread warning and must not repeat after the first run.
					f.clock.Advance(time.Hour)
					rbg1 := f.run(nil, "check", "--if-due", "--notify")
					if rbg1.code != 0 {
						t.Fatalf("check --if-due --notify #1 exit = %d\nstderr: %s", rbg1.code, rbg1.stderr)
					}
					sentAfterFirst := f.notifier.Sent()
					if !tc.readable && len(sentAfterFirst) != 0 {
						t.Errorf("background check sent notification on unread clone alone: %+v", sentAfterFirst)
					}
					if tc.readable && len(sentAfterFirst) != 1 {
						t.Errorf("background check sent %d notifications with readable update, want 1: %+v", len(sentAfterFirst), sentAfterFirst)
					}
					f.clock.Advance(30 * time.Minute)
					rbg2 := f.run(nil, "check", "--if-due", "--notify")
					if rbg2.code != 0 {
						t.Fatalf("check --if-due --notify #2 exit = %d\nstderr: %s", rbg2.code, rbg2.stderr)
					}
					if got := f.notifier.Sent(); len(got) != len(sentAfterFirst) {
						t.Errorf("background check repeated notification: %+v", got)
					}

					// With --if-due skipping the check, check JSON omits unread.
					rbg3 := f.run(nil, "check", "--if-due", "--json")
					if rbg3.code != 0 {
						t.Fatalf("check --if-due --json exit = %d\nstderr: %s", rbg3.code, rbg3.stderr)
					}
					var skipped map[string]any
					if err := json.Unmarshal([]byte(rbg3.stdout), &skipped); err != nil {
						t.Fatalf("check --if-due --json decode: %v", err)
					}
					if skipped["ran"] != false {
						t.Errorf("check --if-due ran = %v, want false (last check should count as success)", skipped["ran"])
					}
					if _, hasUnread := skipped["unread"]; hasUnread {
						t.Errorf("check --if-due --json should omit unread when not run: %s", rbg3.stdout)
					}

					unlock()
					if !maps.Equal(f.homeTree(), before) {
						t.Error("check modified skills directories on disk")
					}
				})
			})
		}
	}
	_ = text.Language
}

func TestCheckJSONOmitsUnreadWhenEverythingIsReadable(t *testing.T) {
	f := newFixture(t)
	addReadableClone(t, f)
	r := f.ok("check", "--json")
	if r.stderr != "" {
		t.Errorf("stderr = %q, want empty", r.stderr)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &raw); err != nil {
		t.Fatalf("check --json: %v\n%s", err, r.stdout)
	}
	if _, ok := raw["unread"]; ok {
		t.Errorf("check --json must omit unread when empty: %s", r.stdout)
	}
}
