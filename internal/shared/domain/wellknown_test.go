package domain_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestLockEntryExcludesWellKnownFieldsFromJSON(t *testing.T) {
	entry := domain.LockEntry{
		Name:            "ui-taste",
		Source:          "uizze.sh",
		SourceType:      "well-known",
		SourceURL:       "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
		SourceBaseURL:   "https://uizze.sh",
		WellKnownDigest: "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814",
		InstalledAt:     "2026-11-22T10:00:00.000Z",
		UpdatedAt:       "2026-11-22T10:00:00.000Z",
	}

	lockData, err := json.Marshal(domain.SkillsLock{
		Version:  3,
		Entries:  []domain.LockEntry{entry},
		Revision: "rev",
	})
	if err != nil {
		t.Fatalf("Marshal SkillsLock: %v", err)
	}
	entryData, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("Marshal LockEntry: %v", err)
	}

	for _, payload := range []string{string(entryData), string(lockData)} {
		for _, forbidden := range []string{
			"sourceBaseUrl",
			"source_base_url",
			"SourceBaseURL",
			"wellKnownDigest",
			"well_known_digest",
			"WellKnownDigest",
			"sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814",
		} {
			if strings.Contains(payload, forbidden) {
				t.Errorf("marshaled LockEntry leaked %q: %s", forbidden, payload)
			}
		}
	}
}

func TestUpdateCandidateWebJSON(t *testing.T) {
	at := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	base := domain.UpdateCandidate{
		ID:                  "c-web",
		Target:              domain.LockID("ui-taste"),
		Skills:              []string{domain.LockID("ui-taste")},
		FromSHA:             "from",
		InstalledSHAAtStage: "from",
		ToCommit:            "",
		ToSHA:               "to",
		StagedPath:          "/staging/c-web",
		FileChanges:         []domain.FileChange{},
		FrontmatterDelta:    domain.FrontmatterDelta{Changed: []string{}},
		Labels:              []domain.Label{domain.LabelTextOnly},
		RulesetVersion:      1,
		FirstSeenAt:         at,
		State:               domain.CandidatePending,
	}

	t.Run("omits web when nil", func(t *testing.T) {
		data, err := json.Marshal(base)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		if strings.Contains(string(data), `"web"`) {
			t.Fatalf("expected web field to be omitted when nil, got %s", data)
		}
		var back domain.UpdateCandidate
		if err := json.Unmarshal(data, &back); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if back.Web != nil {
			t.Fatalf("Web = %+v, want nil", back.Web)
		}
	})

	t.Run("reads older state without web field", func(t *testing.T) {
		oldState := `{"candidates":[{"id":"c-old","target":"lock:old","skills":["lock:old"],"from_sha":"a","installed_sha_at_stage":"a","to_commit":"b","to_sha":"c","staged_path":"/s","file_changes":[],"frontmatter_delta":{"changed":[]},"labels":["text_only"],"ruleset_version":1,"first_seen_at":"2026-11-21T10:00:00Z","state":"pending"}],"skips":[],"checks":{"last_run":"0001-01-01T00:00:00Z","last_success":"0001-01-01T00:00:00Z","last_failed":false},"notified":{"candidate_ids":[],"check_failure":false}}`
		var st domain.PersistedState
		if err := json.Unmarshal([]byte(oldState), &st); err != nil {
			t.Fatalf("Unmarshal old state: %v", err)
		}
		if len(st.Candidates) != 1 || st.Candidates[0].ID != "c-old" || st.Candidates[0].Web != nil {
			t.Fatalf("Candidates = %+v, want one candidate with nil Web", st.Candidates)
		}
	})

	t.Run("round-trips web update with snake_case keys", func(t *testing.T) {
		c := base
		c.Web = &domain.WebUpdate{
			FromDigest: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
			ToDigest:   "sha256:2222222222222222222222222222222222222222222222222222222222222222",
			SourceURL:  "https://uizze.sh/.well-known/skills/ui-taste/SKILL.md",
		}
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		want := `"web":{"from_digest":"` + c.Web.FromDigest + `","to_digest":"` + c.Web.ToDigest + `","source_url":"` + c.Web.SourceURL + `"}`
		if !strings.Contains(string(data), want) {
			t.Fatalf("marshaled candidate lacks %s: %s", want, data)
		}
		var back domain.UpdateCandidate
		if err := json.Unmarshal(data, &back); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if back.Web == nil || *back.Web != *c.Web {
			t.Fatalf("Web = %+v, want %+v", back.Web, c.Web)
		}
	})
}
