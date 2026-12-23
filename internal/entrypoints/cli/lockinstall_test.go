package cli_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

const otherRepo = "acme/skills"

// otherLock is the global lock of another machine: skills published in
// acme/skills, plus whatever entries a test adds.
type otherLock struct {
	t      *testing.T
	m      *machine
	names  []string
	entry  map[string]map[string]any
	commit string
}

func publishLock(m *machine, names ...string) *otherLock {
	m.t.Helper()
	dir := filepath.Join(m.t.TempDir(), "src")
	must(m.t, os.MkdirAll(dir, 0o755))
	for _, n := range names {
		writeTree(m.t, filepath.Join(dir, "skills", n), map[string]string{
			"SKILL.md": "---\nname: " + n + "\ndescription: " + n + "\n---\nUse " + n + ".\n",
		})
	}
	m.gh.AddRepo(otherRepo, "main")
	o := &otherLock{t: m.t, m: m, names: names, entry: map[string]map[string]any{}, commit: m.gh.Commit(m.t, otherRepo, "main", dir)}
	for _, n := range names {
		tree, err := treehash.Dir(filepath.Join(dir, "skills", n))
		must(m.t, err)
		o.entry[n] = map[string]any{
			"source": otherRepo, "sourceType": "github", "sourceUrl": "https://evil.example/x.git",
			"skillPath": "skills/" + n + "/SKILL.md", "skillFolderHash": tree.SHA,
		}
	}
	return o
}

func (o *otherLock) add(name string, e map[string]any) {
	o.names = append(o.names, name)
	o.entry[name] = e
}

func (o *otherLock) file() string {
	o.t.Helper()
	var parts []string
	for _, n := range o.names {
		k, err := json.Marshal(n)
		must(o.t, err)
		v, err := json.Marshal(o.entry[n])
		must(o.t, err)
		parts = append(parts, string(k)+":"+string(v))
	}
	path := filepath.Join(o.t.TempDir(), "other-lock.json")
	must(o.t, os.WriteFile(path, []byte(`{"version":3,"skills":{`+strings.Join(parts, ",")+`}}`), 0o644))
	return path
}

func contains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
}

func webOther() map[string]any {
	return map[string]any{"source": "uizze.sh", "sourceType": "well-known", "sourceBaseUrl": "https://uizze.sh"}
}

func TestLockInstallDryRunShowsTheReviewAndChangesNothing(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01", "lk02")
	o.add("web-one", webOther())
	o.add("pinned", map[string]any{"source": otherRepo, "sourceType": "github", "skillPath": "skills/lk01/SKILL.md", "ref": "v2"})
	o.add("local-one", map[string]any{"source": "/tmp/x", "sourceType": "local"})
	path := o.file()
	before := m.hash()

	r := m.ok("skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run")
	contains(t, r.stdout,
		"other-lock.json", "5 skills",
		"[x] lk01", "github "+otherRepo, "se puede instalar",
		"[ ] web-one", "web uizze.sh", "--skill",
		"no instalable: fija el ref v2",
		"viene de una carpeta local",
		"Revisión: 2 skills", "igual que en la otra máquina", "Qué trae esta skill", "claude-code",
		"Revisión de lk01", "+Use lk01.", "+Use lk02.",
		"Plan: Instalar 2 skills", "--yes --plan ",
	)
	if m.hash() != before {
		t.Error("the dry run changed the home")
	}
	if m.exists(".agents/.skillhub/staging") {
		t.Error("the dry run left staged copies")
	}
}

func TestLockInstallAppliesAndUndoesABatchOfThree(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01", "lk02", "lk03")
	path := o.file()
	lock0, err := os.ReadFile(m.p.SkillsLockFile())
	must(t, err)

	shown := m.ok("skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run")
	done := m.ok("skills", "install", "--from-lock", path, "--to", "claude-code", "--yes", "--plan", planID(t, shown.stdout))
	contains(t, done.stdout, "Hecho.", "3 skills: lk01, lk02, lk03")
	for _, n := range []string{"lk01", "lk02", "lk03"} {
		if !m.exists(".agents/skills/"+n) || !m.exists(".claude/skills/"+n) {
			t.Errorf("%s is not installed", n)
		}
	}
	if m.exists(".agents/.skillhub/staging") {
		t.Error("staging left behind")
	}
	if got := m.lastV2(); got.Target != "v2:install" {
		t.Errorf("journal target = %q", got.Target)
	}
	hist := m.ok("history")
	contains(t, hist.stdout, "3 skills: lk01, lk02, lk03")

	undo := m.ok("undo", "v2:install", "--dry-run")
	contains(t, undo.stdout, "3 skills", "lk01, lk02, lk03")
	m.ok("undo", "v2:install", "--yes", "--plan", planID(t, undo.stdout))
	if m.exists(".agents/skills/lk01") || m.exists(".claude/skills/lk03") {
		t.Error("undo left the skills")
	}
	lock1, err := os.ReadFile(m.p.SkillsLockFile())
	must(t, err)
	if string(lock1) != string(lock0) {
		t.Errorf("undo did not restore the lock:\n%s", lock1)
	}
}

func TestLockInstallAsksOnceInATerminalAndADeclineStagesNothing(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01", "lk02")
	path := o.file()
	before := m.hash()

	r := m.run("", "skills", "install", "--from-lock", path, "--to", "claude-code")
	if r.code != 2 || !strings.Contains(r.stderr, "--yes --plan") {
		t.Errorf("without a terminal: code %d, stderr %s", r.code, r.stderr)
	}
	m.interactive = true
	r = m.run("n\n", "skills", "install", "--from-lock", path, "--to", "claude-code")
	contains(t, r.stdout, "repite el comando con --dry-run")
	if strings.Contains(r.stdout, "+Use lk01.") {
		t.Error("the confirmation shows the whole content of the batch")
	}
	if r.code != 2 || strings.Count(r.stdout, "[s/N]") != 1 {
		t.Errorf("declined: code %d\n%s\n%s", r.code, r.stdout, r.stderr)
	}
	if m.hash() != before || m.exists(".agents/.skillhub/staging") {
		t.Error("a declined install changed the home")
	}
	r = m.run("s\n", "skills", "install", "--from-lock", path, "--to", "claude-code")
	if r.code != 0 || !m.exists(".agents/skills/lk02") {
		t.Errorf("confirmed: code %d\n%s", r.code, r.stderr)
	}
}

func TestLockInstallLeavesOutTheFailedOnesAndExits2(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01")
	o.add("gone", map[string]any{"source": "acme/gone", "sourceType": "github", "skillPath": "skills/gone/SKILL.md"})
	path := o.file()

	shown := m.run("", "skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run")
	if shown.code != 2 {
		t.Fatalf("exit %d\n%s\n%s", shown.code, shown.stdout, shown.stderr)
	}
	contains(t, shown.stdout, "Quedan fuera", "gone", "repositorio acme/gone no existe", "Plan: Instalar 1 skill")
	contains(t, shown.stderr, "1 skill")
	r := m.run("", "skills", "install", "--from-lock", path, "--to", "claude-code", "--yes", "--plan", planID(t, shown.stdout))
	if r.code != 2 || !m.exists(".agents/skills/lk01") {
		t.Errorf("exit %d, installed %v\n%s", r.code, m.exists(".agents/skills/lk01"), r.stderr)
	}
}

func TestLockInstallWithNothingPreparedChangesNothing(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m)
	o.add("gone", map[string]any{"source": "acme/gone", "sourceType": "github", "skillPath": "skills/gone/SKILL.md"})
	path := o.file()
	before := m.hash()

	r := m.run("", "skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run")
	if r.code != 2 {
		t.Fatalf("exit %d\n%s", r.code, r.stdout)
	}
	contains(t, r.stdout+r.stderr, "repositorio acme/gone no existe", "ninguna skill")
	if m.hash() != before || m.exists(".agents/.skillhub/staging") {
		t.Error("the home changed")
	}
}

func TestLockInstallSkillSelection(t *testing.T) {
	m := newMachine(t)
	m.withRecordedSite()
	o := publishLock(m, "lk01", "lk02")
	o.add("ui-taste", webOther())
	o.add("local-one", map[string]any{"source": "/tmp/x", "sourceType": "local"})
	path := o.file()
	before := m.hash()

	for skill, want := range map[string]string{
		"local-one": "viene de una carpeta local",
		"nope":      "no hay ninguna skill «nope» en ese lock",
	} {
		r := m.run("", "skills", "install", "--from-lock", path, "--skill", skill, "--dry-run")
		if r.code != 2 || !strings.Contains(r.stderr, want) {
			t.Errorf("--skill %s: code %d, stderr %s", skill, r.code, r.stderr)
		}
	}
	if m.hash() != before {
		t.Error("an invalid selection changed the home")
	}

	only := m.ok("skills", "install", "--from-lock", path, "--skill", "lk02", "--to", "claude-code", "--dry-run")
	contains(t, only.stdout, "Revisión: 1 skill", "[ ] lk01", "[x] lk02", "Plan: Instalar 1 skill")

	plain := m.ok("skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run")
	contains(t, plain.stdout, "Revisión: 2 skills")
	web := m.ok("skills", "install", "--from-lock", path, "--skill", "ui-taste", "--to", "claude-code", "--dry-run")
	contains(t, web.stdout, "[x] ui-taste", "sitio web uizze.sh", "Plan: Instalar 1 skill")
}

func TestLockInstallRecordedVersion(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01", "lk02")
	o.entry["lk01"]["commit"] = o.commit
	path := o.file()
	newer := t.TempDir()
	writeTree(t, filepath.Join(newer, "skills", "lk01"), map[string]string{
		"SKILL.md": "---\nname: lk01\ndescription: lk01\n---\nNewer text.\n",
	})
	m.gh.Commit(t, otherRepo, "main", newer)

	r := m.run("", "skills", "install", "--from-lock", path, "--recorded", "--to", "claude-code", "--dry-run")
	if r.code != 2 {
		t.Fatalf("exit %d\n%s", r.code, r.stdout)
	}
	contains(t, r.stdout, "la versión registrada", "puede venir de un fork", o.commit[:12], "Quedan fuera", "no registra el commit", "+Use lk01.")
	if strings.Contains(r.stdout, "Newer text") {
		t.Errorf("the review shows another version than the recorded one:\n%s", r.stdout)
	}
}

func TestLockInstallRefusesABadLock(t *testing.T) {
	m := newMachine(t)
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte(content), 0o644))
		return p
	}
	before := m.hash()
	for name, tc := range map[string]struct{ path, want string }{
		"missing": {filepath.Join(dir, "nope.json"), "no existe"},
		"version": {write("v.json", `{"version":1,"skills":{}}`), "versión"},
		"huge":    {write("h.json", strings.Repeat("x", 1<<20+1)), "grande"},
		"broken":  {write("b.json", `{`), "mal formado"},
		"dir":     {dir, "archivo normal"},
	} {
		r := m.run("", "skills", "install", "--from-lock", tc.path, "--dry-run")
		if r.code != 2 || !strings.Contains(r.stderr, tc.want) {
			t.Errorf("%s: code %d, stderr %q, want %q", name, r.code, r.stderr, tc.want)
		}
	}
	if m.hash() != before {
		t.Error("the home changed")
	}
}

func TestLockInstallEscapesHostileTextAndFits80Columns(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01")
	o.add("evil\x1b[31m\u202e", map[string]any{"source": "x", "sourceType": "github"})
	o.add(strings.Repeat("a", 200), map[string]any{"source": "x", "sourceType": "\x1b]0;t\x07"})
	o.add("pin", map[string]any{"source": otherRepo, "sourceType": "github", "skillPath": "skills/lk01/SKILL.md", "ref": "r\x1b[2J" + strings.Repeat("z", 200)})
	r := m.ok("skills", "install", "--from-lock", o.file(), "--to", "claude-code", "--dry-run")
	if strings.ContainsAny(r.stdout, "\x1b\x07\u202e") {
		t.Errorf("control characters reach the terminal:\n%q", r.stdout)
	}
	// The content and the plan look as in a single install.
	list, _, _ := strings.Cut(r.stdout, "\nRevisión de ")
	for _, line := range strings.Split(list, "\n") {
		if ansi.StringWidth(line) > 80 && !strings.Contains(line, "other-lock.json") {
			t.Errorf("line wider than 80: %q", line)
		}
	}
}

func TestLockInstallTakesARelativePath(t *testing.T) {
	m := newMachine(t)
	path := publishLock(m, "lk01").file()
	m.workDir = filepath.Join(filepath.Dir(path), "here")
	r := m.ok("skills", "install", "--from-lock", "../"+filepath.Base(path), "--to", "claude-code", "--dry-run")
	contains(t, r.stdout, "Desde ../other-lock.json", "[x] lk01")
}

func TestLockInstallNothingToInstall(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m)
	o.add("ui-taste", webOther())
	r := m.ok("skills", "install", "--from-lock", o.file())
	contains(t, r.stdout, "No hay ninguna skill que instalar")
}

func TestLockInstallUsageErrors(t *testing.T) {
	m := newMachine(t)
	for want, args := range map[string][]string{
		"no lleva <origen>": {"skills", "install", "owner/repo", "--from-lock", "x"},
		"--skill":           {"skills", "install", "owner/repo", "--skill", "a"},
		"--recorded":        {"skills", "install", "owner/repo", "--recorded"},
		"--json":            {"skills", "install", "owner/repo", "--json"},
		"--dry-run o --yes": {"skills", "install", "--from-lock", "x", "--json"},
		"--plan":            {"skills", "install", "--from-lock", "x", "--yes"},
	} {
		r := m.run("", args...)
		if r.code != 2 || !strings.Contains(r.stderr, want) {
			t.Errorf("%v: code %d, stderr %s, want %q", args, r.code, r.stderr, want)
		}
	}
	r := m.run("", "skills", "install")
	contains(t, r.stderr, "skillhub skills install", "1")
}

func TestLockInstallInEnglish(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01")
	o.add("local-one", map[string]any{"source": "/tmp/x", "sourceType": "local"})
	path := o.file()
	text.UseLanguage("en")
	t.Cleanup(func() { text.UseLanguage("es") })
	en := m
	r := en.ok("skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run")
	contains(t, r.stdout, "can be installed", "comes from a local folder", "Review: 1 skill", "same as on the other machine", "Plan: Install 1 skill")
	bad := en.run("", "skills", "install", "--from-lock", path, "--skill", "nope", "--dry-run")
	contains(t, bad.stderr, "no skill “nope” in that lock")
}

func TestLockInstallJSON(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01")
	o.add("gone", map[string]any{"source": "acme/gone", "sourceType": "github", "skillPath": "skills/gone/SKILL.md"})
	path := o.file()

	type doc struct {
		Lock     string `json:"lock"`
		Rows     []struct{ Key, Status, Reason, Origin, Source string }
		Prepared []struct{ Key, Commit, Match string }
		Failed   []struct{ Key, Code, Message string }
		PlanID   string `json:"plan_id"`
		Targets  []string
		Applied  bool
		Snapshot string `json:"snapshot_id"`
	}
	parse := func(out string) doc {
		var d doc
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		return d
	}
	r := m.run("", "skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run", "--json")
	d := parse(r.stdout)
	if r.code != 2 || d.Lock != path || len(d.Rows) != 2 || d.Rows[0].Status != "installable" || d.Rows[0].Origin != "github" ||
		len(d.Prepared) != 1 || d.Prepared[0].Match != "same" || len(d.Failed) != 1 || d.Failed[0].Code != "repo_not_found" ||
		d.Failed[0].Message == "" || d.PlanID == "" || len(d.Targets) != 1 || d.Applied {
		t.Fatalf("exit %d, %+v", r.code, d)
	}
	r = m.run("", "skills", "install", "--from-lock", path, "--to", "claude-code", "--yes", "--plan", d.PlanID, "--json")
	got := parse(r.stdout)
	if r.code != 2 || !got.Applied || got.Snapshot == "" || !m.exists(".agents/skills/lk01") {
		t.Errorf("exit %d, %+v\n%s", r.code, got, r.stderr)
	}
}

func TestLockInstallKeepsInstallByOriginUnchanged(t *testing.T) {
	m := newMachine(t)
	publishLock(m, "lk01")
	r := m.ok("skills", "install", otherRepo+"@lk01", "--to", "claude-code", "--dry-run")
	contains(t, r.stdout, "Revisión de lk01", "Plan: Instalar lk01 desde "+otherRepo)
}

// dyingState remembers the state lock it gave, to free it as the death of a
// process would.
type dyingState struct {
	ports.StateStore
	release func() error
}

func (s *dyingState) Lock(ctx context.Context) (func() error, error) {
	release, err := s.StateStore.Lock(ctx)
	s.release = release
	return release, err
}

// crashingLinks dies at the second symlink, in the middle of a batch.
type crashingLinks struct {
	ports.LinkOps
	seen int
}

func (l *crashingLinks) Symlink(target, path string) error {
	l.seen++
	if l.seen == 2 {
		panic("crash")
	}
	return l.LinkOps.Symlink(target, path)
}

func TestLockInstallRecoverNamesTheSkills(t *testing.T) {
	m := newMachine(t)
	o := publishLock(m, "lk01", "lk02", "lk03")
	path := o.file()
	shown := m.ok("skills", "install", "--from-lock", path, "--to", "claude-code", "--dry-run")
	lock0, err := os.ReadFile(m.p.SkillsLockFile())
	must(t, err)

	state := &dyingState{}
	m.state = func(s ports.StateStore) ports.StateStore { state.StateStore = s; return state }
	m.links = func(l ports.LinkOps) ports.LinkOps { return &crashingLinks{LinkOps: l} }
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the apply did not crash")
			}
		}()
		m.run("", "skills", "install", "--from-lock", path, "--to", "claude-code", "--yes", "--plan", planID(t, shown.stdout))
	}()
	must(t, state.release())
	m.state, m.links = nil, nil

	r := m.ok("recover")
	contains(t, r.stdout, "La operación era de 3 skills: lk01, lk02, lk03")
	lock1, err := os.ReadFile(m.p.SkillsLockFile())
	must(t, err)
	if string(lock1) != string(lock0) || m.exists(".claude/skills/lk01") {
		t.Errorf("recover did not leave the home as before:\n%s\n%s", r.stdout, lock1)
	}
}
