package statefile

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

var _ ports.InsightStore = (*Store)(nil)

func insightsFixture(t *testing.T) (*Store, string) {
	t.Helper()
	p := testsupport.NewHome(t).Paths()
	return New(p), p.InsightsFile()
}

// A missing file is an empty one; what is saved is read back as it was,
// summary fields included (a later unit writes them).
func TestInsightsRoundTrip(t *testing.T) {
	s, path := insightsFixture(t)

	got, err := s.LoadInsights()
	if err != nil || len(got.Items) != 0 {
		t.Fatalf("missing file: %+v, %v; want empty and no error", got, err)
	}

	want := domain.InsightsFile{Version: domain.InsightsFileVersion, Items: map[string]domain.InsightEntry{
		"go-testing": {Themes: []string{"testing", "code-quality"}, ThemesSource: "user", ContentTreeSHA: "abc", UpdatedAt: "2026-12-02T10:00:00Z"},
		"other":      {Summary: "Hace algo.", SummarySource: "ai", ContentTreeSHA: "def", UpdatedAt: "2026-12-02T10:00:00Z"},
	}}
	if err := s.SaveInsights(want); err != nil {
		t.Fatalf("SaveInsights: %v", err)
	}
	got, err = s.LoadInsights()
	if err != nil {
		t.Fatalf("LoadInsights: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("insights.json not at Paths.InsightsFile(): %v", err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if len(e.Name()) > 5 && e.Name()[:5] == ".tmp-" {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

// Saving fixes the version, so a caller that forgot it writes a readable file.
func TestInsightsSaveSetsVersion(t *testing.T) {
	s, _ := insightsFixture(t)
	if err := s.SaveInsights(domain.InsightsFile{Items: map[string]domain.InsightEntry{}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadInsights()
	if err != nil || got.Version != domain.InsightsFileVersion {
		t.Errorf("version = %d, err %v; want %d", got.Version, err, domain.InsightsFileVersion)
	}
}

// A corrupt file and one of an unknown version are reported with their own
// errors, and saving never replaces them: a newer version's data is not lost.
func TestInsightsBadFilesAreReportedAndKept(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          error
	}{
		{"corrupt", "{not json", ports.ErrInsightsCorrupt},
		{"empty", "", ports.ErrInsightsCorrupt},
		{"unknown version", `{"version": 99, "items": {}}`, ports.ErrInsightsVersion},
		{"no version", `{"items": {}}`, ports.ErrInsightsVersion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, path := insightsFixture(t)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := s.LoadInsights(); !errors.Is(err, tc.want) {
				t.Errorf("LoadInsights error = %v, want %v", err, tc.want)
			}
			err := s.SaveInsights(domain.InsightsFile{Version: 1, Items: map[string]domain.InsightEntry{"x": {Themes: []string{"testing"}}}})
			if !errors.Is(err, tc.want) {
				t.Errorf("SaveInsights error = %v, want %v", err, tc.want)
			}
			if data, _ := os.ReadFile(path); string(data) != tc.content {
				t.Errorf("the bad file was changed: %q", data)
			}
		})
	}
}

// Writing insights does not touch state.json.
func TestInsightsLeaveStateAlone(t *testing.T) {
	s, _ := insightsFixture(t)
	if err := s.Save(domain.PersistedState{}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(s.paths.StateFile())
	if err := s.SaveInsights(domain.InsightsFile{Version: 1, Items: map[string]domain.InsightEntry{}}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(s.paths.StateFile())
	if string(before) != string(after) {
		t.Errorf("state.json changed")
	}
}
