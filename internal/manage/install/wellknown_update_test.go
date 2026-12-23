package install_test

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

const bom = "\xEF\xBB\xBF"

func openSite(t *testing.T, w *fakes.Web, site, source string) updates.WebSite {
	t.Helper()
	s, err := install.WebOrigin{Web: w}.Open(t.Context(), site, source)
	if err != nil {
		t.Fatalf("Open(%q) = %v", site, err)
	}
	return s
}

// The old index publishes no digest: Lookup asks for nothing, and the digest
// of a download is the one npx skills computes.
func TestWebOriginReadsAnOldIndex(t *testing.T) {
	w := uizzeWeb()
	site := openSite(t, w, uizze, "uizze.sh")

	remote, ok := site.Lookup("ui-taste")
	if want := (updates.WebSkill{SourceURL: uizzeSkill + "/SKILL.md"}); !ok || remote != want {
		t.Errorf("Lookup = %+v, %v, want %+v", remote, ok, want)
	}
	if _, ok := site.Lookup("gone"); ok {
		t.Error("Lookup of a skill the index lacks = true")
	}
	if got := w.URLs(); !slices.Equal(got, []string{uizzeIndex}) {
		t.Errorf("requests before a download = %q", got)
	}

	got, files, err := site.Download(t.Context(), "ui-taste")
	if err != nil {
		t.Fatalf("Download = %v", err)
	}
	if want := (updates.WebSkill{Digest: tasteDigest, SourceURL: uizzeSkill + "/SKILL.md"}); got != want {
		t.Errorf("Download = %+v, want %+v", got, want)
	}
	want := map[string]string{"SKILL.md": tasteMD, "references/palette.md": paletteMD}
	have := map[string]string{}
	for p, b := range files {
		have[p] = string(b)
	}
	if !maps.Equal(have, want) {
		t.Errorf("files = %q", have)
	}
}

// The v0.2.0 index publishes the digest of the artifact, before its byte
// order mark is dropped.
func TestWebOriginReadsAV2Index(t *testing.T) {
	artifact := uizzeSkill + "/SKILL.md"
	w := fakes.NewWeb()
	w.Serve(uizzeIndex, []byte(`{"$schema":"`+v2Schema+`","skills":[{"name":"ui-taste","description":"d",`+
		`"type":"skill-md","url":"ui-taste/SKILL.md","digest":"`+sha256Digest(bom+tasteMD)+`"}]}`))
	w.Serve(artifact, []byte(bom+tasteMD))
	site := openSite(t, w, uizze, "uizze.sh")

	want := updates.WebSkill{Digest: sha256Digest(bom + tasteMD), SourceURL: artifact}
	if got, ok := site.Lookup("ui-taste"); !ok || got != want {
		t.Errorf("Lookup = %+v, %v, want %+v", got, ok, want)
	}
	got, files, err := site.Download(t.Context(), "ui-taste")
	if err != nil || got != want || string(files["SKILL.md"]) != tasteMD {
		t.Errorf("Download = %+v, %q, %v", got, files["SKILL.md"], err)
	}

	w.Serve(artifact, []byte(tasteMD+"tampered\n"))
	if _, _, err := site.Download(t.Context(), "ui-taste"); !errors.Is(err, install.ErrDigestMismatch) {
		t.Errorf("Download of other bytes = %v, want ErrDigestMismatch", err)
	}
}

// A lock entry whose sourceBaseUrl is not its source's website is never
// requested.
func TestWebOriginRefusesASiteThatIsNotTheSource(t *testing.T) {
	for _, tt := range []struct{ site, source string }{
		{"https://evil.example", "uizze.sh"},
		{"http://uizze.sh", "uizze.sh"},
		{"https://user@uizze.sh", "uizze.sh"},
		{"", "uizze.sh"},
	} {
		w := uizzeWeb()
		if _, err := (install.WebOrigin{Web: w}).Open(t.Context(), tt.site, tt.source); !errors.Is(err, install.ErrUnsafeFile) {
			t.Errorf("Open(%q, %q) = %v, want ErrUnsafeFile", tt.site, tt.source, err)
		}
		if got := w.URLs(); len(got) != 0 {
			t.Errorf("Open(%q) requested %q", tt.site, got)
		}
	}
}

func TestWebOriginRecognizesAnInstalledFolder(t *testing.T) {
	md := func(s string) map[string][]byte { return map[string][]byte{"SKILL.md": []byte(s)} }
	old := map[string][]byte{"SKILL.md": []byte(tasteMD), "references/palette.md": []byte(paletteMD)}
	extra := md(tasteMD)
	extra["notes.md"] = []byte("mine\n")
	tests := []struct {
		name   string
		digest string
		files  map[string][]byte
		want   bool
	}{
		{"old format", tasteDigest, old, true},
		{"old format, edited", tasteDigest, md(tasteMD), false},
		{"artifact", sha256Digest(tasteMD), md(tasteMD), true},
		{"artifact published with a BOM", sha256Digest(bom + tasteMD), md(tasteMD), true},
		{"artifact, edited", sha256Digest(tasteMD), md(tasteMD + "x"), false},
		{"artifact, extra file", sha256Digest(tasteMD), extra, false},
		{"no SKILL.md", sha256Digest(""), map[string][]byte{}, false},
	}
	for _, tt := range tests {
		if got := (install.WebOrigin{}).Installed(tt.digest, tt.files); got != tt.want {
			t.Errorf("%s: Installed = %v, want %v", tt.name, got, tt.want)
		}
	}
}
