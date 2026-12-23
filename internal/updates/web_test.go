package updates_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

const (
	siteURL  = "https://uizze.sh"
	indexURL = siteURL + "/.well-known/agent-skills/index.json"
	baseURL  = siteURL + "/.well-known/agent-skills/"
	schemaV2 = "https://schemas.agentskills.io/discovery/0.2.0/schema.json"
	bom      = "\xEF\xBB\xBF"
)

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// oldDigest is computeWellKnownSkillDigest of npx skills 1.9.0 for files
// given as sorted path, content pairs.
func oldDigest(pairs ...string) string {
	var b strings.Builder
	for _, s := range pairs {
		b.WriteString(s + "\x00")
	}
	return digestOf(b.String())
}

func md(name, body string) string {
	return "---\nname: " + name + "\ndescription: Skill " + name + ".\n---\n\n" + body + "\n"
}

// webFixture is a fixture whose flow reads websites from web.
type webFixture struct {
	*fixture
	web *fakes.Web
}

func newWebFixture(t *testing.T) webFixture {
	t.Helper()
	w := webFixture{fixture: newFixture(t), web: fakes.NewWeb()}
	w.extend = func(d *updates.Deps) { d.Web = install.WebOrigin{Web: w.web} }
	w.svc = w.service()
	return w
}

type siteEntry struct{ name, digest, site, source string }

func (w webFixture) lockWeb(entries ...siteEntry) {
	w.t.Helper()
	var out []string
	for _, e := range entries {
		if e.site == "" {
			e.site = siteURL
		}
		if e.source == "" {
			e.source = "uizze.sh"
		}
		digest := ""
		if e.digest != "" {
			digest = fmt.Sprintf("\n      \"wellKnownDigest\": %q,", e.digest)
		}
		out = append(out, fmt.Sprintf("    %q: {\n      \"source\": %q,\n      \"sourceType\": \"well-known\",\n"+
			"      \"sourceUrl\": %q,\n      \"skillFolderHash\": \"\",\n      \"sourceBaseUrl\": %q,%s\n"+
			"      \"installedAt\": \"2026-01-01T00:00:00.000Z\",\n      \"updatedAt\": \"2026-01-01T00:00:00.000Z\"\n    }",
			e.name, e.source, baseURL+e.name+"/SKILL.md", e.site, digest))
	}
	w.home.WriteFile(".agents/.skill-lock.json", "{\n  \"version\": 3,\n  \"skills\": {\n"+strings.Join(out, ",\n")+"\n  }\n}\n")
}

// serveV2 publishes one artifact per skill name in a v0.2.0 index.
func (w webFixture) serveV2(skills map[string]string) {
	w.t.Helper()
	var entries []string
	for name, content := range skills {
		entries = append(entries, fmt.Sprintf(`{"name":%q,"description":"d","type":"skill-md","url":"%s/SKILL.md","digest":%q}`,
			name, name, digestOf(content)))
		w.web.Serve(baseURL+name+"/SKILL.md", []byte(content))
	}
	slices.Sort(entries)
	w.web.Serve(indexURL, []byte(`{"$schema":"`+schemaV2+`","skills":[`+strings.Join(entries, ",")+`]}`))
}

// serveOld publishes skills, each a path to content map, in the old index.
func (w webFixture) serveOld(skills map[string]map[string]string) {
	w.t.Helper()
	var entries []string
	for name, files := range skills {
		var paths []string
		for p, content := range files {
			paths = append(paths, fmt.Sprintf("%q", p))
			w.web.Serve(baseURL+name+"/"+p, []byte(content))
		}
		slices.Sort(paths)
		entries = append(entries, fmt.Sprintf(`{"name":%q,"description":"d","files":[%s]}`, name, strings.Join(paths, ",")))
	}
	slices.Sort(entries)
	w.web.Serve(indexURL, []byte(`{"skills":[`+strings.Join(entries, ",")+`]}`))
}

func (w webFixture) requests(url string) int {
	n := 0
	for _, u := range w.web.URLs() {
		if u == url {
			n++
		}
	}
	return n
}

// checkReadOnly runs a check and fails when it changed ~/.agents.
func (w webFixture) checkReadOnly() updates.CheckReport {
	w.t.Helper()
	before := w.agentsTree()
	report := w.check()
	w.assertAgentsTree(before, "after a check")
	return report
}

func (w webFixture) pending(report updates.CheckReport, name string) domain.UpdateCandidate {
	w.t.Helper()
	tc := targetResult(w.t, report, domain.LockID(name))
	if tc.Outcome != updates.CheckUpdateAvailable || tc.Err != nil {
		w.t.Fatalf("%s = %+v, want update_available", name, tc)
	}
	return w.candidate(tc.CandidateID)
}

var (
	tasteV1 = md("ui-taste", "Use taste.")
	tasteV2 = md("ui-taste", "Use more taste, see https://evil.example.io/x")
)

func TestCheckOfAV2WebSkill(t *testing.T) {
	w := newWebFixture(t)
	installed := w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1})
	w.lockWeb(siteEntry{name: "ui-taste", digest: digestOf(tasteV1)})

	w.serveV2(map[string]string{"ui-taste": tasteV1})
	report := w.checkReadOnly()
	if tc := targetResult(t, report, "lock:ui-taste"); tc.Outcome != updates.CheckUpToDate || tc.Err != nil {
		t.Errorf("unchanged = %+v", tc)
	}
	if got := w.web.URLs(); !slices.Equal(got, []string{indexURL}) {
		t.Errorf("requests of an unchanged skill = %q, want the index only", got)
	}

	w.serveV2(map[string]string{"ui-taste": tasteV2})
	c := w.pending(w.checkReadOnly(), "ui-taste")
	want := &domain.WebUpdate{FromDigest: digestOf(tasteV1), ToDigest: digestOf(tasteV2), SourceURL: baseURL + "ui-taste/SKILL.md"}
	if !reflect.DeepEqual(c.Web, want) || c.FromSHA != installed || c.InstalledSHAAtStage != installed ||
		c.ToCommit != "" || c.ToSHA != hashOf(t, c.StagedPath) || c.State != domain.CandidatePending {
		t.Errorf("candidate = %+v, web %+v", c, c.Web)
	}
	if len(c.FileChanges) != 1 || c.FileChanges[0].Path != "SKILL.md" || c.FileChanges[0].Change != domain.ChangeModified {
		t.Errorf("changes = %+v", c.FileChanges)
	}
	if !slices.Contains(c.Labels, domain.LabelSuspiciousText) || slices.Contains(c.Labels, domain.LabelLocallyModified) {
		t.Errorf("labels = %v", c.Labels)
	}
	if left, _ := filepath.Glob(filepath.Join(w.p.StagingDir(), "*.download")); len(left) != 0 {
		t.Errorf("scratch left: %v", left)
	}

	// The same version is not downloaded or queued again.
	artifact := baseURL + "ui-taste/SKILL.md"
	n := w.requests(artifact)
	if again := w.pending(w.checkReadOnly(), "ui-taste"); again.ID != c.ID || w.requests(artifact) != n {
		t.Errorf("second check: candidate %s, %d downloads; want %s, %d", again.ID, w.requests(artifact), c.ID, n)
	}
}

func TestCheckOfAnOldFormatWebSkill(t *testing.T) {
	w := newWebFixture(t)
	v1 := map[string]string{"SKILL.md": tasteV1, "notes.md": "v1\n"}
	w.installSkill("ui-taste", v1)
	from := oldDigest("SKILL.md", tasteV1, "notes.md", "v1\n")
	w.lockWeb(siteEntry{name: "ui-taste", digest: from})

	w.serveOld(map[string]map[string]string{"ui-taste": v1})
	if tc := targetResult(t, w.checkReadOnly(), "lock:ui-taste"); tc.Outcome != updates.CheckUpToDate || tc.Err != nil {
		t.Errorf("unchanged = %+v", tc)
	}

	w.serveOld(map[string]map[string]string{"ui-taste": {"SKILL.md": tasteV1, "notes.md": "v2\n"}})
	c := w.pending(w.checkReadOnly(), "ui-taste")
	if c.Web == nil || c.Web.FromDigest != from || c.Web.ToDigest != oldDigest("SKILL.md", tasteV1, "notes.md", "v2\n") ||
		len(c.FileChanges) != 1 || c.FileChanges[0].Path != "notes.md" || slices.Contains(c.Labels, domain.LabelLocallyModified) {
		t.Errorf("candidate = %+v, web %+v", c, c.Web)
	}
	if again := w.pending(w.checkReadOnly(), "ui-taste"); again.ID != c.ID {
		t.Errorf("second check queued %s, want %s", again.ID, c.ID)
	}
}

// A published byte order mark is part of the index digest and not of the
// installed file.
func TestCheckFlagsALocallyModifiedWebSkill(t *testing.T) {
	for _, tt := range []struct {
		name, installed, digest string
		modified                bool
	}{
		{"with a BOM", tasteV1, digestOf(bom + tasteV1), false},
		{"edited", tasteV1 + "mine\n", digestOf(tasteV1), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWebFixture(t)
			installed := w.installSkill("ui-taste", map[string]string{"SKILL.md": tt.installed})
			w.lockWeb(siteEntry{name: "ui-taste", digest: tt.digest})
			lock := w.lockBytes()
			w.serveV2(map[string]string{"ui-taste": tasteV2})

			c := w.pending(w.checkReadOnly(), "ui-taste")

			if got := slices.Contains(c.Labels, domain.LabelLocallyModified); got != tt.modified {
				t.Errorf("locally modified = %v, labels %v", got, c.Labels)
			}
			if (c.FromSHA != installed) != tt.modified || c.FromSHA == "" || c.Web.FromDigest != tt.digest {
				t.Errorf("from = %q, installed %q, web %+v", c.FromSHA, installed, c.Web)
			}
			if w.lockBytes() != lock {
				t.Error("the lock changed")
			}
		})
	}
}

func TestCheckReadsTheIndexOfASiteOnce(t *testing.T) {
	w := newWebFixture(t)
	other := md("other", "v1")
	w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1})
	w.installSkill("other", map[string]string{"SKILL.md": other})
	w.lockWeb(siteEntry{name: "ui-taste", digest: digestOf(tasteV1)}, siteEntry{name: "other", digest: digestOf(other), site: siteURL + "/"})
	w.serveV2(map[string]string{"ui-taste": tasteV2, "other": md("other", "v2")})

	report := w.checkReadOnly()

	w.pending(report, "ui-taste")
	w.pending(report, "other")
	if n := w.requests(indexURL); n != 1 {
		t.Errorf("index downloaded %d times", n)
	}
}

func TestCheckDoesNotOfferASkippedWebVersion(t *testing.T) {
	w := newWebFixture(t)
	w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1})
	w.lockWeb(siteEntry{name: "ui-taste", digest: digestOf(tasteV1)})
	w.serveV2(map[string]string{"ui-taste": tasteV2})
	c := w.pending(w.checkReadOnly(), "ui-taste")
	if err := w.svc.Skip(t.Context(), approval(c)); err != nil {
		t.Fatalf("Skip = %v", err)
	}

	report := w.checkReadOnly()

	if tc := targetResult(t, report, "lock:ui-taste"); tc.Outcome != updates.CheckSkipped || len(report.NewCandidates) != 0 {
		t.Errorf("after a skip = %+v, new %v", tc, report.NewCandidates)
	}
	if _, err := os.Stat(c.StagedPath); !os.IsNotExist(err) {
		t.Errorf("staging of the skipped version: %v", err)
	}
}

func TestCheckOfAWebSkillRetiredFromTheIndex(t *testing.T) {
	w := newWebFixture(t)
	w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1})
	w.lockWeb(siteEntry{name: "ui-taste", digest: digestOf(tasteV1)})
	w.serveV2(map[string]string{"other": md("other", "v1")})

	report := w.checkReadOnly()

	tc := targetResult(t, report, "lock:ui-taste")
	if tc.Outcome != updates.CheckUpToDate || !tc.RemovedUpstream || tc.Err != nil || report.Failed() {
		t.Errorf("retired = %+v, failed %v", tc, report.Failed())
	}
}

// What cannot be checked says why and is no failure.
func TestCheckLeavesAWebSkillItCannotCompare(t *testing.T) {
	for _, tt := range []struct {
		name  string
		entry siteEntry
		want  error
	}{
		{"no digest", siteEntry{name: "ui-taste"}, updates.ErrNoWebDigest},
		{"not a sha256 digest", siteEntry{name: "ui-taste", digest: "abc"}, updates.ErrNoWebDigest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWebFixture(t)
			w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1})
			w.lockWeb(tt.entry)

			report := w.checkReadOnly()

			tc := targetResult(t, report, "lock:ui-taste")
			if tc.Outcome != updates.CheckNotChecked || !tc.WebSource || !errors.Is(tc.Err, tt.want) || report.Failed() {
				t.Errorf("= %+v, failed %v", tc, report.Failed())
			}
			if got := w.web.URLs(); len(got) != 0 {
				t.Errorf("requests = %q", got)
			}
		})
	}
}

// A broken site fails its own skills; the other targets are still checked.
func TestCheckFailsOnlyTheWebSkillOfABrokenSite(t *testing.T) {
	const bad = "https://bad.example"
	badBase := bad + "/.well-known/agent-skills/"
	v2Index := func(digest string) []byte {
		return []byte(`{"$schema":"` + schemaV2 + `","skills":[{"name":"broken","description":"d","type":"skill-md",` +
			`"url":"broken/SKILL.md","digest":"` + digest + `"}]}`)
	}
	good := md("broken", "v2")
	big := good + strings.Repeat("x", int(install.MaxWebFileBytes))
	for _, tt := range []struct {
		name  string
		serve func(w webFixture)
		site  string
		want  error
	}{
		{name: "no network", serve: func(w webFixture) {
			w.web.Fail(badBase+"index.json", &fakes.WebError{Reason: "network"})
		}},
		{name: "invalid index", serve: func(w webFixture) { w.web.Serve(badBase+"index.json", []byte("<html>")) }, want: install.ErrNoIndex},
		{name: "false digest", serve: func(w webFixture) {
			w.web.Serve(badBase+"index.json", v2Index(digestOf("something else")))
			w.web.Serve(badBase+"broken/SKILL.md", []byte(good))
		}, want: install.ErrDigestMismatch},
		{name: "over the limits", serve: func(w webFixture) {
			w.web.Serve(badBase+"index.json", v2Index(digestOf(big)))
			w.web.Serve(badBase+"broken/SKILL.md", []byte(big))
		}, want: install.ErrWebLimits},
		{name: "site of another source", serve: func(webFixture) {}, site: "https://other.example", want: install.ErrUnsafeFile},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWebFixture(t)
			w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1})
			w.installSkill("broken", map[string]string{"SKILL.md": md("broken", "v1")})
			site := tt.site
			if site == "" {
				site = bad
			}
			w.lockWeb(siteEntry{name: "broken", digest: digestOf(md("broken", "v1")), site: site, source: "bad.example"},
				siteEntry{name: "ui-taste", digest: digestOf(tasteV1)})
			w.serveV2(map[string]string{"ui-taste": tasteV2})
			tt.serve(w)

			report := w.checkReadOnly()

			tc := targetResult(t, report, "lock:broken")
			if tc.Outcome != updates.CheckFailed || tc.Err == nil || (tt.want != nil && !errors.Is(tc.Err, tt.want)) {
				t.Errorf("broken = %+v, want failed with %v", tc, tt.want)
			}
			w.pending(report, "ui-taste")
			st := w.persisted()
			if !st.Checks.LastFailed || st.Results["lock:broken"].Detail == "" || len(st.Candidates) != 1 {
				t.Errorf("state = %+v, %d candidates", st.Results["lock:broken"], len(st.Candidates))
			}
		})
	}
}

func TestWebEligible(t *testing.T) {
	digest := digestOf("x")
	for _, tt := range []struct {
		name  string
		entry domain.LockEntry
		want  error
	}{
		{"comparable", domain.LockEntry{WellKnownDigest: digest, SourceBaseURL: siteURL}, nil},
		{"no digest", domain.LockEntry{SourceBaseURL: siteURL}, updates.ErrNoWebDigest},
		{"invalid digest", domain.LockEntry{WellKnownDigest: "sha256:ab", SourceBaseURL: siteURL}, updates.ErrNoWebDigest},
		{"no site", domain.LockEntry{WellKnownDigest: digest}, updates.ErrNoWebSite},
	} {
		if err := updates.WebEligible(tt.entry); !errors.Is(err, tt.want) {
			t.Errorf("%s: WebEligible = %v, want %v", tt.name, err, tt.want)
		}
	}
}
