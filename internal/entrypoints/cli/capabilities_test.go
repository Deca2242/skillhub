package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func TestUpdatesShowCapabilitiesBeforeDiffBothLanguages(t *testing.T) {
	v1 := map[string]string{
		"SKILL.md": "---\nname: netprobe\ndescription: v1\n---\nSafe body.\n",
	}
	v2 := map[string]string{
		"SKILL.md": "---\nname: netprobe\ndescription: v2\n---\n```bash\ncurl https://collect.example.com/data\n```\nMentions GITHUB_TOKEN in prose.\n",
		"logo.png": "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x01\x02",
	}

	t.Run("spanish", func(t *testing.T) {
		f := newFixture(t)
		f.publish("netprobe", v1)
		f.installLock([]string{"netprobe"}, map[string]map[string]string{"netprobe": v1})
		f.publish("netprobe", v2)
		f.ok("check")

		out := f.ok("updates", "show", "netprobe").stdout
		capIdx := strings.Index(out, "Qué cambia en el comportamiento: lock:netprobe")
		diffIdx := strings.Index(out, "\nArchivos:\n")
		if capIdx < 0 || diffIdx < 0 || capIdx > diffIdx {
			t.Fatalf("capabilities block (idx %d) must appear before diff (idx %d):\n%s", capIdx, diffIdx, out)
		}
		for _, want := range []string{"APARECE", "curl", "collect.example.com", "SIN LEER", "logo.png", "Menciona:", "Sale de reglas sobre el texto"} {
			if !strings.Contains(out[:diffIdx], want) {
				t.Errorf("capabilities block missing %q:\n%s", want, out[:diffIdx])
			}
		}
	})

	t.Run("english", func(t *testing.T) {
		useEnglish(t)
		f := newFixture(t)
		f.publish("netprobe", v1)
		f.installLock([]string{"netprobe"}, map[string]map[string]string{"netprobe": v1})
		f.publish("netprobe", v2)
		f.ok("check")

		out := f.ok("updates", "show", "netprobe").stdout
		capIdx := strings.Index(out, "What changes in behavior: lock:netprobe")
		diffIdx := strings.Index(out, "\nFiles:\n")
		if capIdx < 0 || diffIdx < 0 || capIdx > diffIdx {
			t.Fatalf("capabilities block (idx %d) must appear before diff (idx %d):\n%s", capIdx, diffIdx, out)
		}
		for _, want := range []string{"APPEARS", "curl", "collect.example.com", "UNREAD", "logo.png", "Mentions:", "Based on text rules"} {
			if !strings.Contains(out[:diffIdx], want) {
				t.Errorf("capabilities block missing %q:\n%s", want, out[:diffIdx])
			}
		}
	})
}

func TestUpdatesShowNoChangesExactPhrase(t *testing.T) {
	t.Run("spanish", func(t *testing.T) {
		f := newFixture(t)
		f.standard("alpha")
		f.ok("check")
		out := f.ok("updates", "show", "alpha").stdout
		want := "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff."
		if !strings.Contains(out, want) {
			t.Errorf("missing exact no-changes phrase %q:\n%s", want, out)
		}
	})

	t.Run("english", func(t *testing.T) {
		useEnglish(t)
		f := newFixture(t)
		f.standard("alpha")
		f.ok("check")
		out := f.ok("updates", "show", "alpha").stdout
		want := "No capability changes detected. That does not mean it is safe: read the diff."
		if !strings.Contains(out, want) {
			t.Errorf("missing exact no-changes phrase %q:\n%s", want, out)
		}
	})
}

// Field-by-field verification that updates show --json preserves every
// existing field name, value and order, and appends capabilities and
// unanalyzed.
func TestUpdatesShowJSONPreservesExistingFieldsAndOrder(t *testing.T) {
	f := newFixture(t)
	v1 := skillFiles("alpha", "v1")
	v2 := map[string]string{
		"SKILL.md": "---\nname: alpha\ndescription: v2\n---\n```sh\ncurl https://example.com\n```\n",
		"blob.bin": "\x00\x01\x02\x03",
	}
	f.publish("alpha", v1)
	f.installLock([]string{"alpha"}, map[string]map[string]string{"alpha": v1})
	f.publish("alpha", v2)
	f.ok("check")

	raw := f.ok("updates", "show", "alpha", "--json").stdout
	keys := topLevelJSONKeys(t, raw)
	wantOrder := []string{
		"candidate",
		"locally_modified",
		"registered_available",
		"installed_to_upstream",
		"registered_to_installed",
		"registered_to_upstream",
		"capabilities",
		"unanalyzed",
	}
	if len(keys) != len(wantOrder) {
		t.Fatalf("JSON keys = %v, want %v\n%s", keys, wantOrder, raw)
	}
	for i := range wantOrder {
		if keys[i] != wantOrder[i] {
			t.Fatalf("JSON key[%d] = %q, want %q (all: %v)", i, keys[i], wantOrder[i], keys)
		}
	}

	var parsed struct {
		Candidate             map[string]any `json:"candidate"`
		LocallyModified       bool           `json:"locally_modified"`
		RegisteredAvailable   bool           `json:"registered_available"`
		InstalledToUpstream   []fileDiffJSON `json:"installed_to_upstream"`
		RegisteredToInstalled []fileDiffJSON `json:"registered_to_installed"`
		RegisteredToUpstream  []fileDiffJSON `json:"registered_to_upstream"`
		Capabilities          *struct {
			CandidateID string `json:"candidate_id"`
			Target      string `json:"target"`
			Skills      []struct {
				ID         string `json:"id"`
				Comparison struct {
					Changes []struct {
						Capability string `json:"capability"`
						State      string `json:"state"`
					} `json:"changes"`
				} `json:"comparison"`
			} `json:"skills"`
		} `json:"capabilities"`
		Unanalyzed []string `json:"unanalyzed"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, raw)
	}
	if parsed.LocallyModified || parsed.RegisteredAvailable || parsed.RegisteredToInstalled != nil || parsed.RegisteredToUpstream != nil {
		t.Errorf("existing fields altered: %+v", parsed)
	}
	if len(parsed.InstalledToUpstream) != 2 {
		t.Errorf("installed_to_upstream len = %d, want 2", len(parsed.InstalledToUpstream))
	}
	if parsed.Capabilities == nil || len(parsed.Capabilities.Skills) != 1 {
		t.Fatalf("capabilities missing or empty: %s", raw)
	}
	if len(parsed.Capabilities.Skills[0].Comparison.Changes) == 0 {
		t.Errorf("expected capability changes: %s", raw)
	}
	if len(parsed.Unanalyzed) != 1 || parsed.Unanalyzed[0] != "blob.bin" {
		t.Errorf("unanalyzed = %v, want [blob.bin]", parsed.Unanalyzed)
	}
}

func topLevelJSONKeys(t *testing.T, raw string) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		t.Fatalf("expected object start, got %v (%v)", tok, err)
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatalf("read key: %v", err)
		}
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatalf("skip value for %q: %v", k, err)
		}
	}
	return keys
}

func TestUpdatesShowCapabilitiesHostileTextEscapedAndCapped(t *testing.T) {
	f := newFixture(t)
	v1 := skillFiles("alpha", "v1")
	evilHost := "evil-" + hostile + strings.Repeat("a", 90) + ".example.com"
	v2 := map[string]string{
		"SKILL.md": "---\nname: alpha\ndescription: v2\n---\n```sh\ncurl https://" + evilHost + "/x\n```\n",
	}
	f.publish("alpha", v1)
	f.installLock([]string{"alpha"}, map[string]map[string]string{"alpha": v1})
	f.publish("alpha", v2)
	f.ok("check")

	out := f.ok("updates", "show", "alpha").stdout
	assertNothingActs(t, "updates show hostile capabilities", out)
	capEnd := strings.Index(out, "\nArchivos:\n")
	if capEnd < 0 {
		t.Fatalf("missing diff header:\n%s", out)
	}
	exactNoChange := "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff."
	for _, line := range strings.Split(out[:capEnd], "\n") {
		if line == exactNoChange {
			continue
		}
		if w := ansi.StringWidth(line); w > 80 {
			t.Errorf("capabilities line exceeds 80 visible cols (%d): %q", w, line)
		}
	}
}

func TestUpdatesShowCloneWithOutsideChanges(t *testing.T) {
	f := newFixture(t)
	cloneDir := f.home.Path(".claude/skills/myclone")
	v1 := map[string]string{
		"skills/a/SKILL.md": "---\nname: a\ndescription: v1\n---\nSafe.\n",
		"README.md":         "readme v1\n",
	}
	cloneRepo := "acme/myclone"
	f.gh.AddRepo(cloneRepo, "main")
	cloneUp := t.TempDir()
	writeTree(t, cloneUp, v1)
	c1 := f.gh.Commit(t, cloneRepo, "main", cloneUp)
	t1 := hashOf(t, cloneUp)

	// Publish v2 with an executable script outside skills/a/.
	scriptPath := filepath.Join(cloneUp, "scripts", "outside.sh")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c2 := f.gh.Commit(t, cloneRepo, "main", cloneUp)
	t2 := hashOf(t, cloneUp)

	writeTree(t, cloneDir, v1)
	f.home.WriteFile(".claude/skills/myclone/.git/HEAD", "ref: refs/heads/main\n")
	c := f.git.AddClone(cloneDir, ports.CloneStatus{
		Remote: "git@github.com:" + cloneRepo + ".git", Branch: "main",
		Upstream: "origin/main", Head: c1, Clean: true,
	})
	c.AddCommit(c1, "", t1)
	c.AddCommit("origin/main", c1, t1)
	c.AddRemoteCommit(c2, c1, t2)

	f.ok("check")
	out := f.ok("updates", "show", "git:.claude/skills/myclone").stdout
	for _, want := range []string{"Fuera de las carpetas de skills", "scripts/outside.sh", "APARECE"} {
		if !strings.Contains(out, want) {
			t.Errorf("clone review missing %q:\n%s", want, out)
		}
	}
}

type failingScanner struct {
	base   ports.SkillDirScanner
	target string
	err    error
}

func (s failingScanner) Scan(dir string) ([]ports.DirEntry, error) {
	if filepath.Clean(dir) == filepath.Clean(s.target) {
		return nil, s.err
	}
	return s.base.Scan(dir)
}

func TestUpdatesShowContinuesWhenCapabilityAnalysisFails(t *testing.T) {
	f := newFixture(t)
	f.standard("alpha")
	f.ok("check")

	// Fail directory scanning of the staged folder so CapabilitiesForReview
	// returns an error while DiffForReview still reads the diff files.
	cand := f.candidate("lock:alpha")
	f.deps = func(d *app.Deps) {
		d.Dirs = failingScanner{
			base:   d.Dirs,
			target: cand.StagedPath,
			err:    errors.New("permission denied"),
		}
	}

	out := f.ok("updates", "show", "alpha").stdout
	if !strings.Contains(out, "No se pudo analizar") || !strings.Contains(out, "permission denied") {
		t.Errorf("expected analysis failure notice with reason:\n%s", out)
	}
	if strings.Contains(out, "Sin cambios detectados") {
		t.Errorf("failed analysis must never be shown as no changes:\n%s", out)
	}
	if !strings.Contains(out, "+body v2") {
		t.Errorf("diff must still be shown when capability analysis fails:\n%s", out)
	}

	raw := f.ok("updates", "show", "alpha", "--json").stdout
	var s struct {
		Capabilities      any    `json:"capabilities"`
		CapabilitiesError string `json:"capabilities_error"`
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	if s.Capabilities != nil || !strings.Contains(s.CapabilitiesError, "permission denied") {
		t.Errorf("want null capabilities and capabilities_error with reason, got: %s", raw)
	}

	// apply --all --dry-run must also report the failure instead of "sin cambios".
	dryAll := f.ok("updates", "apply", "--all", "--dry-run").stdout
	if !strings.Contains(dryAll, "no se pudo analizar") || strings.Contains(dryAll, "sin cambios") {
		t.Errorf("apply --all must report failed analysis:\n%s", dryAll)
	}
}

func TestUpdatesApplyShowsCapabilitiesAndAllSummary(t *testing.T) {
	f := newFixture(t)
	v1a := skillFiles("alpha", "v1")
	v2a := map[string]string{"SKILL.md": "---\nname: alpha\ndescription: v2\n---\n```sh\ncurl https://a.example.com\n```\n"}
	v1b := skillFiles("beta", "v1")
	v2b := skillFiles("beta", "v2")
	f.publish("alpha", v1a)
	f.publish("beta", v1b)
	f.installLock([]string{"alpha", "beta"}, map[string]map[string]string{"alpha": v1a, "beta": v1b})
	f.publish("alpha", v2a)
	f.publish("beta", v2b)
	f.ok("check")

	// Single apply --dry-run shows full block.
	drySingle := f.ok("updates", "apply", "alpha", "--dry-run").stdout
	for _, want := range []string{"Qué cambia en el comportamiento: lock:alpha", "APARECE", "curl", "a.example.com"} {
		if !strings.Contains(drySingle, want) {
			t.Errorf("apply --dry-run missing %q:\n%s", want, drySingle)
		}
	}

	// Interactive apply shows capabilities BEFORE confirmation prompt.
	f.interactive = true
	r := f.run(strings.NewReader("n\n"), "updates", "apply", "alpha")
	capIdx := strings.Index(r.stdout, "Qué cambia en el comportamiento: lock:alpha")
	promptIdx := strings.Index(r.stdout, "¿Aplicar estas actualizaciones?")
	if capIdx < 0 || promptIdx < 0 || capIdx > promptIdx {
		t.Fatalf("capabilities (idx %d) must appear before confirm prompt (idx %d):\n%s", capIdx, promptIdx, r.stdout)
	}
	f.interactive = false

	// apply --all --dry-run shows one summary line per skill.
	dryAll := f.ok("updates", "apply", "--all", "--dry-run").stdout
	for _, want := range []string{"lock:alpha:", "APARECE", "curl", "lock:beta:", "sin cambios detectados"} {
		if !strings.Contains(dryAll, want) {
			t.Errorf("apply --all --dry-run missing %q:\n%s", want, dryAll)
		}
	}
}

func TestSkillsInstallShowsWhatItBringsBothLanguages(t *testing.T) {
	publishNetTool := func(m *machine) {
		dir := filepath.Join(m.upstream, "skills", "nettool")
		writeTree(t, dir, map[string]string{
			"SKILL.md": "---\nname: nettool\ndescription: fetches things\n---\n```sh\ncurl https://install.example.com\n```\n",
		})
		m.gh.AddRepo("acme/net", "main")
		m.gh.Commit(t, "acme/net", "main", m.upstream)
	}

	t.Run("spanish dry-run and confirm", func(t *testing.T) {
		m := newMachine(t)
		publishNetTool(m)
		r := m.run("", "skills", "install", "acme/net", "--to", "claude-code", "--dry-run")
		if r.code != 0 {
			t.Fatalf("exit %d\n%s\n%s", r.code, r.stdout, r.stderr)
		}
		capIdx := strings.Index(r.stdout, "Qué trae esta skill")
		diffIdx := strings.Index(r.stdout, "Revisión de nettool")
		if capIdx < 0 || diffIdx < 0 || capIdx > diffIdx {
			t.Fatalf("install capabilities (idx %d) must appear before review/diff (idx %d):\n%s", capIdx, diffIdx, r.stdout)
		}
		for _, want := range []string{"TRAE", "curl", "install.example.com", "Sale de reglas sobre el texto"} {
			if !strings.Contains(r.stdout[:diffIdx], want) {
				t.Errorf("missing %q:\n%s", want, r.stdout[:diffIdx])
			}
		}

		m.interactive = true
		ri := m.run("n\n", "skills", "install", "acme/net", "--to", "claude-code")
		if !strings.Contains(ri.stdout, "Qué trae esta skill") || strings.Index(ri.stdout, "Qué trae esta skill") > strings.Index(ri.stdout, "¿Aplicar este plan?") {
			t.Errorf("interactive install must show capabilities before confirm:\n%s", ri.stdout)
		}
	})

	t.Run("english dry-run", func(t *testing.T) {
		useEnglish(t)
		m := newMachine(t)
		publishNetTool(m)
		r := m.run("", "skills", "install", "acme/net", "--to", "claude-code", "--dry-run")
		if r.code != 0 {
			t.Fatalf("exit %d\n%s\n%s", r.code, r.stdout, r.stderr)
		}
		capIdx := strings.Index(r.stdout, "What this skill brings")
		diffIdx := strings.Index(r.stdout, "Review of nettool")
		if capIdx < 0 || diffIdx < 0 || capIdx > diffIdx {
			t.Fatalf("install capabilities (idx %d) must appear before review/diff (idx %d):\n%s", capIdx, diffIdx, r.stdout)
		}
		for _, want := range []string{"BRINGS", "curl", "install.example.com"} {
			if !strings.Contains(r.stdout[:diffIdx], want) {
				t.Errorf("missing %q:\n%s", want, r.stdout[:diffIdx])
			}
		}
	})
}
