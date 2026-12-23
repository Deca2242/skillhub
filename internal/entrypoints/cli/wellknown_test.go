package cli_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/httpsget"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// The site of these tests answers as uizze.sh did when L84 read it: the old
// index at /.well-known/agent-skills/, recorded as curl prints it.
const (
	webIndexURL = "https://uizze.sh/.well-known/agent-skills/index.json"
	webSkillURL = "https://uizze.sh/.well-known/agent-skills/ui-taste"
	webIndex    = `{"skills":[{"name":"ui-taste","description":"Taste for UI.","files":["SKILL.md","references/palette.md"]}]}`
	webSkillMD  = "---\nname: ui-taste\ndescription: Taste for UI.\n---\n\nUse taste.\n"
	// webEntry is the entry npx skills 1.9.0 writes for this index with
	// npx skills add https://uizze.sh --skill ui-taste -g (node ran its
	// globalWellKnownLockEntry and computeWellKnownSkillDigest), as the lock
	// indents it.
	webEntry = `    "ui-taste": {
      "source": "uizze.sh",
      "sourceType": "well-known",
      "sourceUrl": "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
      "skillFolderHash": "",
      "sourceBaseUrl": "https://uizze.sh",
      "wellKnownDigest": "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814",
      "installedAt": "2026-11-22T10:00:00.000Z",
      "updatedAt": "2026-11-22T10:00:00.000Z"
    }`
)

// curlGet is the command the curl adapter runs for url with limit.
func curlGet(url string, limit int64) ports.Command {
	return ports.Command{Name: "curl", Args: []string{
		"-q", "--silent", "--show-error", "--fail", "--max-time", "30", "--proto", "=https", "--location", "--max-redirs", "0",
		"--max-filesize", strconv.FormatInt(limit, 10), "--globoff", url,
	}}
}

// recordedSite is the real curl adapter over a fake runner that answers the
// recorded site: no test reaches the network.
func recordedSite(t *testing.T) *fakes.ProcessRunner {
	t.Helper()
	runner := fakes.NewProcessRunner()
	runner.ExpectAlways(curlGet(webIndexURL, 1<<20), ports.Result{Stdout: []byte(webIndex)}, nil)
	runner.ExpectAlways(curlGet(webSkillURL+"/SKILL.md", 8<<20), ports.Result{Stdout: []byte(webSkillMD)}, nil)
	// Each file gets the per-file limit while the total has room.
	runner.ExpectAlways(curlGet(webSkillURL+"/references/palette.md", 8<<20), ports.Result{Stdout: []byte("# Palette\n")}, nil)
	return runner
}

func (m *machine) withRecordedSite() *fakes.ProcessRunner {
	m.t.Helper()
	runner := recordedSite(m.t)
	web, err := httpsget.New(runner)
	must(m.t, err)
	m.web = web
	return runner
}

// skills install https://uizze.sh@ui-taste reviews, plans and applies a
// website skill as it does a GitHub one, writes the entry npx writes, and
// undo v2:install leaves the home as it was.
func TestInstallOfAWebsiteSkillThroughTheCommandLine(t *testing.T) {
	m := newMachine(t)
	runner := m.withRecordedSite()
	lock0, err := os.ReadFile(m.p.SkillsLockFile())
	must(t, err)

	shown := m.ok("skills", "install", "https://uizze.sh@ui-taste", "--to", "claude-code", "--dry-run")
	for _, want := range []string{
		"Revisión de ui-taste (sitio web uizze.sh (no es GitHub), árbol",
		"references/palette.md", "+Use taste.",
		"Plan: Instalar ui-taste desde sitio web uizze.sh (no es GitHub)",
		"Origen: sitio web uizze.sh (no es GitHub), " + webSkillURL + "/SKILL.md",
		`"sourceType": "well-known"`,
	} {
		if !strings.Contains(shown.stdout, want) {
			t.Errorf("the dry run lacks %q:\n%s", want, shown.stdout)
		}
	}
	if m.exists(".agents/skills/ui-taste") || m.exists(".agents/.skillhub/staging") {
		t.Fatal("the dry run installed or left a staged copy")
	}
	before := m.homeLines()

	m.ok("skills", "install", "https://uizze.sh@ui-taste", "--to", "claude-code", "--yes", "--plan", planID(t, shown.stdout))
	if !m.exists(".agents/skills/ui-taste/references/palette.md") || !m.exists(".claude/skills/ui-taste") {
		t.Fatal("the install did not publish the skill and its link")
	}
	lock, err := os.ReadFile(m.p.SkillsLockFile())
	must(t, err)
	if !strings.Contains(string(lock), webEntry) {
		t.Errorf("the lock lacks the entry npx writes:\n%s\nwant\n%s", lock, webEntry)
	}
	for _, c := range runner.Commands() {
		if c.Name != "curl" || !slices.Contains(c.Args, "--proto") {
			t.Errorf("ran %v", c)
		}
	}

	m.approve("undo", "v2:install", "--to", m.lastV2().SnapshotID)
	if got := m.homeLines(); !slices.Equal(got, before) {
		t.Errorf("undo v2:install did not leave the home as it was:\n%s", lineDiff(before, got))
	}
	if after, err := os.ReadFile(m.p.SkillsLockFile()); err != nil || string(after) != string(lock0) {
		t.Errorf("lock after undo:\n%s", after)
	}
}

// An http:// website is refused, in Spanish, with exit 2 and nothing
// written or run.
func TestInstallRefusesAnHTTPWebsite(t *testing.T) {
	m := newMachine(t)
	runner := m.withRecordedSite()
	before := m.hash()
	r := m.run("", "skills", "install", "http://uizze.sh@ui-taste", "--to", "claude-code", "--dry-run")
	if r.code != 2 || !strings.Contains(r.stderr, "un sitio web se lee solo por https") {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if m.hash() != before || len(runner.Commands()) != 0 {
		t.Errorf("the refusal wrote something or ran %v", runner.Commands())
	}
}

// site serves the recorded site with md as the SKILL.md of ui-taste.
func (m *machine) site(md string) {
	m.t.Helper()
	runner := fakes.NewProcessRunner()
	runner.ExpectAlways(curlGet(webIndexURL, 1<<20), ports.Result{Stdout: []byte(webIndex)}, nil)
	runner.ExpectAlways(curlGet(webSkillURL+"/SKILL.md", 8<<20), ports.Result{Stdout: []byte(md)}, nil)
	runner.ExpectAlways(curlGet(webSkillURL+"/references/palette.md", 8<<20), ports.Result{Stdout: []byte("# Palette\n")}, nil)
	web, err := httpsget.New(runner)
	must(m.t, err)
	m.web = web
}

// siteIndex serves only an index, or a curl failure with exit code exit.
func (m *machine) siteIndex(body string, exit int) {
	m.t.Helper()
	runner := fakes.NewProcessRunner()
	for _, url := range []string{webIndexURL, strings.Replace(webIndexURL, "agent-skills", "skills", 1)} {
		runner.ExpectAlways(curlGet(url, 1<<20), ports.Result{Stdout: []byte(body), ExitCode: exit, Stderr: []byte("curl: (6) Could not resolve host")}, nil)
	}
	web, err := httpsget.New(runner)
	must(m.t, err)
	m.web = web
}

// installedWeb is a machine whose only skill is ui-taste from uizze.sh.
func installedWeb(t *testing.T) *machine {
	t.Helper()
	m := newMachine(t)
	m.writeLock(nil)
	// The machine's git clone would need GitHub.
	must(t, os.RemoveAll(m.h.Path(graphtest.KarpathyClone)))
	m.withRecordedSite()
	shown := m.ok("skills", "install", "https://uizze.sh@ui-taste", "--to", "claude-code", "--dry-run")
	m.ok("skills", "install", "https://uizze.sh@ui-taste", "--to", "claude-code", "--yes", "--plan", planID(t, shown.stdout))
	return m
}

const webNext = "---\nname: ui-taste\ndescription: Taste for UI.\n---\n\nUse better taste.\n"

// lineOf is the line of out that starts with prefix.
func lineOf(out, prefix string) string {
	for l := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), prefix) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

func wantAll(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q:\n%s", what, w, got)
		}
	}
}

// wantNoCommit fails on a commit column left empty or a digest shown as one.
func wantNoCommit(t *testing.T, what, got string) {
	t.Helper()
	for _, bad := range []string{"commit ,", "commit  ", "sha256:", "versión  "} {
		if strings.Contains(got, bad) {
			t.Errorf("%s shows %q:\n%s", what, bad, got)
		}
	}
}

// A website skill goes through check, list, show, apply, history and undo
// as a GitHub one does, with the site where a commit would be.
func TestUpdateOfAWebsiteSkillThroughTheCommandLine(t *testing.T) {
	m := installedWeb(t)
	m.site(webNext)

	check := m.ok("check")
	wantAll(t, "check", lineOf(check.stdout, "lock:ui-taste"), "actualización disponible")

	list := m.ok("updates", "list")
	wantAll(t, "list", lineOf(list.stdout, "lock:ui-taste"), "sitio web uizze.sh", "pendiente")
	wantNoCommit(t, "list", list.stdout)

	show := m.ok("updates", "show", "ui-taste")
	wantAll(t, "show", show.stdout, "A:          sitio web uizze.sh, árbol ",
		"El sitio no publica commits: apruebas exactamente el contenido que se muestra.", "+Use better taste.")
	wantNoCommit(t, "show", show.stdout)

	var js struct {
		Candidate struct {
			ToCommit string `json:"to_commit"`
			Web      struct {
				SourceURL string `json:"source_url"`
			} `json:"web"`
		} `json:"candidate"`
	}
	raw := m.ok("updates", "show", "ui-taste", "--json")
	must(t, json.Unmarshal([]byte(raw.stdout), &js))
	if js.Candidate.ToCommit != "" || js.Candidate.Web.SourceURL != webSkillURL+"/SKILL.md" {
		t.Errorf("show --json candidate = %+v", js.Candidate)
	}

	dry := m.ok("updates", "apply", "ui-taste", "--dry-run")
	wantAll(t, "apply --dry-run", dry.stdout, "sitio web uizze.sh (árbol ", "El sitio no publica commits")
	wantNoCommit(t, "apply --dry-run", dry.stdout)

	all := m.ok("updates", "apply", "--all", "--yes")
	wantAll(t, "apply --all", all.stdout, "lock:ui-taste")
	if got := m.readFile(".agents/skills/ui-taste/SKILL.md"); got != webNext {
		t.Errorf("installed SKILL.md = %q", got)
	}

	hist := m.ok("history")
	line := hist.stdout[strings.Index(hist.stdout, "\n")+1:]
	wantAll(t, "history", line, "sitio web uizze.sh")
	wantNoCommit(t, "history", hist.stdout)

	m.ok("undo", "ui-taste")
	if got := m.readFile(".agents/skills/ui-taste/SKILL.md"); got != webSkillMD {
		t.Errorf("SKILL.md after undo = %q", got)
	}
}

func TestSkipOfAWebsiteSkillNamesTheSite(t *testing.T) {
	m := installedWeb(t)
	m.site(webNext)
	m.ok("check")
	dry := m.ok("updates", "skip", "ui-taste", "--dry-run")
	wantAll(t, "skip --dry-run", dry.stdout, "Se omitiría lo que publica hoy el sitio web uizze.sh para lock:ui-taste.")
	done := m.ok("updates", "skip", "ui-taste")
	wantAll(t, "skip", done.stdout, "Omitido lo que publica hoy el sitio web uizze.sh", "hasta que el sitio publique otro contenido")
}

// An edited website skill says it has changes of the user and shows one
// diff, installed to website; history does not show its digest as a commit.
func TestUpdateOfAnEditedWebsiteSkill(t *testing.T) {
	m := installedWeb(t)
	must(t, os.WriteFile(filepath.Join(m.p.StoreDir(), "ui-taste", "SKILL.md"), []byte(webSkillMD+"mine\n"), 0o644))
	m.site(webNext)
	m.ok("check")

	show := m.ok("updates", "show", "ui-taste")
	wantAll(t, "show", show.stdout, "cambios tuyos", "lo que publica hoy el sitio web", "== instalada → sitio web ==", "-mine")
	wantNoCommit(t, "show", show.stdout)
	if strings.Contains(show.stdout, "registrada") || strings.Contains(show.stdout, "del autor") {
		t.Errorf("show speaks of a registered or author version:\n%s", show.stdout)
	}

	m.ok("updates", "apply", "ui-taste", "--yes")
	hist := m.ok("history")
	wantAll(t, "history", hist.stdout, "sitio web uizze.sh")
	wantNoCommit(t, "history", hist.stdout)
}

// Each failure of a website has its own words, never the raw English error;
// --json keeps the raw one.
func TestCheckWordsTheFailuresOfAWebsite(t *testing.T) {
	badDigest := `{"$schema":"https://schemas.agentskills.io/discovery/0.2.0/schema.json","skills":[{"name":"ui-taste","type":"skill-md","description":"x","url":"ui-taste/SKILL.md","digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`
	archive := `{"$schema":"https://schemas.agentskills.io/discovery/0.2.0/schema.json","skills":[{"name":"ui-taste","type":"archive","description":"x","url":"ui-taste.tar.gz","digest":"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]}`
	for _, tt := range []struct {
		name, index, md string
		exit            int
		want            string
	}{
		{name: "offline", exit: 6, want: "no se pudo leer el sitio web"},
		{name: "no index", index: "<html>", want: "ya no publica su lista de skills"},
		{name: "digest", index: badDigest, md: webNext, want: "no coincide con lo que anuncia el sitio web"},
		{name: "archive", index: archive, want: "comprimida"},
		{name: "too large", exit: 63, want: "supera los límites de descarga"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := installedWeb(t)
			m.siteIndex(tt.index, tt.exit)
			if tt.md != "" {
				runner := fakes.NewProcessRunner()
				runner.ExpectAlways(curlGet(webIndexURL, 1<<20), ports.Result{Stdout: []byte(tt.index)}, nil)
				runner.ExpectAlways(curlGet(webSkillURL+"/SKILL.md", 8<<20), ports.Result{Stdout: []byte(tt.md)}, nil)
				web, err := httpsget.New(runner)
				must(t, err)
				m.web = web
			}
			r := m.run("", "check")
			line := lineOf(r.stdout, "lock:ui-taste")
			wantAll(t, "check", line, "revisión fallida: ", tt.want)
			if r.code == 0 || strings.Contains(line, "https://") || strings.Contains(line, "al día") || strings.Contains(line, "se instaló nada") {
				t.Errorf("exit %d, line %q", r.code, line)
			}
			j := m.run("", "check", "--json")
			wantAll(t, "check --json", j.stdout, `"outcome": "failed"`, `"error": "`)
		})
	}
}

func TestCheckTellsAWebsiteStoppedPublishingASkill(t *testing.T) {
	m := installedWeb(t)
	m.siteIndex(`{"skills":[{"name":"other","description":"x","files":["SKILL.md"]}]}`, 0)
	r := m.ok("check")
	wantAll(t, "check", lineOf(r.stdout, "lock:ui-taste"), "al día", "el sitio web ya no publica esta skill")
	show := m.ok("skills", "show", "ui-taste")
	wantAll(t, "skills show", show.stdout, "Sitio web (no es GitHub): uizze.sh", "el sitio web ya no publica esta skill")
	if strings.Contains(show.stdout, "Repositorio") || strings.Contains(show.stdout, "Hash del lock") {
		t.Errorf("skills show speaks of a repository:\n%s", show.stdout)
	}
}

// A website skill that cannot be compared says why and does not fail the
// check; --json keeps not_checked and web_source.
func TestCheckTellsWhyAWebsiteSkillCannotBeChecked(t *testing.T) {
	for _, tt := range []struct{ name, key, want string }{
		{"no digest", "wellKnownDigest", "no guarda una huella válida"},
		{"no address", "sourceBaseUrl", "no guarda la dirección del sitio web"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := installedWeb(t)
			lock, err := os.ReadFile(m.p.SkillsLockFile())
			must(t, err)
			must(t, os.WriteFile(m.p.SkillsLockFile(), []byte(strings.Replace(string(lock), `"`+tt.key+`"`, `"x`+tt.key+`"`, 1)), 0o644))
			r := m.ok("check")
			wantAll(t, "check", lineOf(r.stdout, "lock:ui-taste"), "no se puede revisar", tt.want)
			j := m.ok("check", "--json")
			wantAll(t, "check --json", j.stdout, `"outcome": "not_checked"`, `"web_source": true`)
		})
	}
	t.Run("no website reader", func(t *testing.T) {
		m := installedWeb(t)
		m.web = nil
		r := m.ok("check")
		wantAll(t, "check", lineOf(r.stdout, "lock:ui-taste"), "no hay un lector de sitios web")
	})
}

// The same words in English.
func TestWebsiteUpdateTextsInEnglish(t *testing.T) {
	m := installedWeb(t)
	m.site(webNext)
	text.UseLanguage(text.LangEN)
	t.Cleanup(func() { text.UseLanguage(text.LangES) })
	m.ok("check")
	show := m.ok("updates", "show", "ui-taste")
	wantAll(t, "show", show.stdout, "To:         website uizze.sh, tree ",
		"The website publishes no commits: you approve exactly the content shown.")
	m.siteIndex("", 6)
	r := m.run("", "check")
	wantAll(t, "check", lineOf(r.stdout, "lock:ui-taste"), "the website could not be read")
}

// What a website sends prints escaped.
func TestWebsiteTextPrintsEscaped(t *testing.T) {
	m := installedWeb(t)
	m.site(webNext + "\x1b]0;owned\x07\n")
	m.ok("check")
	show := m.ok("updates", "show", "ui-taste")
	if strings.ContainsAny(show.stdout, "\x1b\x07") {
		t.Errorf("show prints control characters:\n%q", show.stdout)
	}
}

// homeLines lists every path, mode, file content hash and link content of
// the home, skillhub's state and cache left out, and the levels that only
// hold them: they keep the journal and the snapshots of what ran.
func (m *machine) homeLines() []string {
	m.t.Helper()
	var out []string
	skip := []string{m.p.StateDir(), m.p.CacheDir()}
	err := filepath.WalkDir(m.h.Root(), func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if slices.Contains(skip, p) {
			return filepath.SkipDir
		}
		if slices.ContainsFunc(skip, func(s string) bool { return strings.HasPrefix(s, p+string(filepath.Separator)) }) {
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		line := p + " " + info.Mode().String()
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			line += " -> " + target
		case info.Mode().IsRegular():
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			line += " " + hex.EncodeToString(sum[:])
		}
		out = append(out, line)
		return nil
	})
	must(m.t, err)
	return out
}

// lineDiff is what differs between two listings.
func lineDiff(before, after []string) string {
	var b strings.Builder
	for _, l := range before {
		if !slices.Contains(after, l) {
			b.WriteString("- " + l + "\n")
		}
	}
	for _, l := range after {
		if !slices.Contains(before, l) {
			b.WriteString("+ " + l + "\n")
		}
	}
	return b.String()
}

func (m *machine) readFile(rel string) string {
	m.t.Helper()
	data, err := os.ReadFile(m.h.Path(rel))
	must(m.t, err)
	return string(data)
}
