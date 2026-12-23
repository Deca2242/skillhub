package skillslock_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestReadDecodesWellKnownFields(t *testing.T) {
	f := newFixture(t, fixtureBytes(t, "lock-well-known.json"))

	lock, err := f.store.Read()
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	got := entryByName(t, lock, "ui-taste")
	want := domain.LockEntry{
		Name:            "ui-taste",
		Source:          "uizze.sh",
		SourceType:      "well-known",
		SourceURL:       "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
		SourceBaseURL:   "https://uizze.sh",
		WellKnownDigest: "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814",
		InstalledAt:     "2026-11-22T10:00:00.000Z",
		UpdatedAt:       "2026-11-22T10:00:00.000Z",
	}
	got.Raw = nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entry = %+v, want %+v", got, want)
	}

	t.Run("rejects non-string well-known fields", func(t *testing.T) {
		tests := []struct {
			name, data string
		}{
			{name: "sourceBaseUrl number", data: `{"version": 3, "skills": {"a": {"sourceBaseUrl": 5}}}`},
			{name: "wellKnownDigest bool", data: `{"version": 3, "skills": {"a": {"wellKnownDigest": true}}}`},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				bf := newFixture(t, []byte(tt.data))
				if _, err := bf.store.Read(); !errors.Is(err, skillslock.ErrMalformedLock) {
					t.Errorf("Read error = %v, want ErrMalformedLock", err)
				}
			})
		}
	})
}

func TestUpdateEntryWebExactBytes(t *testing.T) {
	at := time.Date(2026, 12, 21, 14, 30, 45, 789_000_000, time.FixedZone("ART", -3*3600))
	const wantUpdatedAt = `"updatedAt": "2026-12-21T17:30:45.789Z"`
	const newDigest = "sha256:9999999999999999999999999999999999999999999999999999999999999999"

	origWithNL := fixtureBytes(t, "lock-well-known.json")
	if !bytes.HasSuffix(origWithNL, []byte("\n")) {
		t.Fatal("fixture lock-well-known.json must end with a newline")
	}
	origNoNL := bytes.TrimSuffix(origWithNL, []byte("\n"))

	tests := []struct {
		name        string
		orig        []byte
		entry       string
		oldDigest   string
		oldURL      string
		newURL      string
		oldAt       string
		wantRef     string
		wantSkillNm string
	}{
		{
			name:      "standard entry with trailing newline",
			orig:      origWithNL,
			entry:     "ui-taste",
			oldDigest: "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814",
			oldURL:    "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
			newURL:    "https://uizze.sh/.well-known/skills/ui-taste/SKILL.md",
			oldAt:     `"updatedAt": "2026-11-22T10:00:00.000Z"`,
		},
		{
			name:      "standard entry without trailing newline",
			orig:      origNoNL,
			entry:     "ui-taste",
			oldDigest: "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814",
			oldURL:    "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
			newURL:    "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
			oldAt:     `"updatedAt": "2026-11-22T10:00:00.000Z"`,
		},
		{
			name:        "entry with ref and unknown keys",
			orig:        origWithNL,
			entry:       "ui-custom",
			oldDigest:   "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			oldURL:      "https://custom.example/.well-known/agent-skills/ui-custom/SKILL.md",
			newURL:      "https://custom.example/.well-known/skills/ui-custom/SKILL.md",
			oldAt:       `"updatedAt": "2026-11-21T09:00:00.000Z"`,
			wantRef:     "v1",
			wantSkillNm: "original-ui",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, tt.orig)
			before, err := f.store.Read()
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			oldEntry := entryByName(t, before, tt.entry)

			err = f.store.UpdateEntry(tt.entry, ports.LockEntryUpdate{
				WebDigest: newDigest,
				SourceURL: tt.newURL,
				UpdatedAt: at,
			})
			if err != nil {
				t.Fatalf("UpdateEntry: %v", err)
			}

			want := replaceOnce(t, string(tt.orig), `"wellKnownDigest": "`+tt.oldDigest+`"`, `"wellKnownDigest": "`+newDigest+`"`)
			want = replaceOnce(t, want, `"sourceUrl": "`+tt.oldURL+`"`, `"sourceUrl": "`+tt.newURL+`"`)
			want = replaceOnce(t, want, tt.oldAt, wantUpdatedAt)

			gotBytes := f.content(t)
			if string(gotBytes) != want {
				t.Errorf("lock after web update:\n got: %s\nwant: %s", gotBytes, want)
			}

			after, err := f.store.Read()
			if err != nil {
				t.Fatalf("Read after update: %v", err)
			}
			newEntry := entryByName(t, after, tt.entry)
			if newEntry.WellKnownDigest != newDigest || newEntry.SourceURL != tt.newURL || newEntry.UpdatedAt != "2026-12-21T17:30:45.789Z" {
				t.Errorf("updated entry = %+v", newEntry)
			}
			if newEntry.SkillFolderHash != "" || newEntry.SourceBaseURL != oldEntry.SourceBaseURL || newEntry.InstalledAt != oldEntry.InstalledAt || newEntry.Ref != tt.wantRef {
				t.Errorf("preserved fields changed: got %+v, old %+v", newEntry, oldEntry)
			}
			if tt.wantSkillNm != "" && !bytes.Contains(newEntry.Raw, []byte(`"skillName": "`+tt.wantSkillNm+`"`)) {
				t.Errorf("skillName lost:\n%s", newEntry.Raw)
			}

			// RestoreEntry with the snapshot bytes brings back the exact original file.
			if err := f.store.RestoreEntry(tt.entry, oldEntry.Raw); err != nil {
				t.Fatalf("RestoreEntry: %v", err)
			}
			if restored := f.content(t); !bytes.Equal(restored, tt.orig) {
				t.Errorf("restored lock is not byte-identical:\n got: %s\nwant: %s", restored, tt.orig)
			}
		})
	}
}

func TestUpdateEntryWebRefusesUnsupportedVersion(t *testing.T) {
	base := string(fixtureBytes(t, "lock-well-known.json"))
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	update := ports.LockEntryUpdate{
		WebDigest: "sha256:9999999999999999999999999999999999999999999999999999999999999999",
		SourceURL: "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
		UpdatedAt: at,
	}

	tests := []struct {
		name, data string
	}{
		{name: "version 2", data: replaceOnce(t, base, `"version": 3,`, `"version": 2,`)},
		{name: "version 4", data: replaceOnce(t, base, `"version": 3,`, `"version": 4,`)},
		{name: "version 3.0", data: replaceOnce(t, base, `"version": 3,`, `"version": 3.0,`)},
		{name: "version as a string", data: replaceOnce(t, base, `"version": 3,`, `"version": "3",`)},
		{name: "no version", data: replaceOnce(t, base, `"version": 3,`, ``)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, []byte(tt.data))
			if err := f.store.UpdateEntry("ui-taste", update); !errors.Is(err, ports.ErrUnsupportedLockVersion) {
				t.Errorf("UpdateEntry error = %v, want ErrUnsupportedLockVersion", err)
			}
			if got := f.content(t); !bytes.Equal(got, f.orig) || f.writes() != 0 {
				t.Errorf("lock changed:\n%s", got)
			}
		})
	}
}

func TestUpdateEntryWebConcurrentChange(t *testing.T) {
	const neighborUpdatedAt = "2026-10-02T08:00:00.000Z"
	update := ports.LockEntryUpdate{
		WebDigest: "sha256:9999999999999999999999999999999999999999999999999999999999999999",
		SourceURL: "https://uizze.sh/.well-known/skills/ui-taste/SKILL.md",
		UpdatedAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
	}

	npxWritesNeighbor := func(f lockFixture, onReads ...int) func() []byte {
		reads := 0
		stamp := neighborUpdatedAt
		var last []byte
		f.files.Fail = func(c fakes.Call) error {
			if c.Op != "ReadFile" {
				return nil
			}
			reads++
			if !slices.Contains(onReads, reads) {
				return nil
			}
			content := strings.SplitN(f.files.Tree(f.path)[f.path], " ", 3)[2]
			next := fmt.Sprintf("2026-12-%02dT00:00:00.000Z", reads)
			last = []byte(strings.Replace(content, stamp, next, 1))
			stamp = next
			f.files.AddFile(f.path, string(last), 0o644)
			return nil
		}
		return func() []byte { return last }
	}

	t.Run("retried once when changed once", func(t *testing.T) {
		f := newFixture(t, fixtureBytes(t, "lock-well-known.json"))
		npx := npxWritesNeighbor(f, 2)

		if err := f.store.UpdateEntry("ui-taste", update); err != nil {
			t.Fatalf("UpdateEntry after one change: %v", err)
		}
		want := replaceOnce(t, string(npx()), "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814", update.WebDigest)
		want = replaceOnce(t, want, "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md", update.SourceURL)
		want = replaceOnce(t, want, `"updatedAt": "2026-11-22T10:00:00.000Z"`, `"updatedAt": "2026-12-21T00:00:00.000Z"`)
		if got := f.content(t); string(got) != want {
			t.Errorf("lock lost a change:\n got: %s\nwant: %s", got, want)
		}
	})

	t.Run("rejected with ErrLockChanged when changed twice", func(t *testing.T) {
		f := newFixture(t, fixtureBytes(t, "lock-well-known.json"))
		npx := npxWritesNeighbor(f, 2, 4)

		if err := f.store.UpdateEntry("ui-taste", update); !errors.Is(err, ports.ErrLockChanged) {
			t.Errorf("error = %v, want ErrLockChanged", err)
		}
		if got := f.content(t); !bytes.Equal(got, npx()) || f.writes() != 0 {
			t.Errorf("lock is not what npx skills last wrote:\n%s", got)
		}
	})
}

func TestUpdateEntryRejectsMixedAndKindMismatchUpdates(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	const digest = "sha256:9999999999999999999999999999999999999999999999999999999999999999"
	const hash = "9999999999999999999999999999999999999999"
	const webURL = "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md"

	base := fixtureBytes(t, "lock-well-known.json")
	withNonEmptyWebHash := []byte(replaceOnce(t, string(base),
		"\"sourceUrl\": \"https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md\",\n      \"skillFolderHash\": \"\",",
		"\"sourceUrl\": \"https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md\",\n      \"skillFolderHash\": \""+hash+"\","))
	withNoSourceType := []byte(`{"version": 3, "skills": {"bare": {"source": "example.com", "sourceUrl": "https://example.com/SKILL.md", "skillFolderHash": "", "wellKnownDigest": "sha256:1111111111111111111111111111111111111111111111111111111111111111", "installedAt": "2026-11-22T10:00:00.000Z", "updatedAt": "2026-11-22T10:00:00.000Z"}}}`)

	tests := []struct {
		name   string
		data   []byte
		entry  string
		update ports.LockEntryUpdate
	}{
		{
			name:   "web digest mixed with folder hash",
			data:   base,
			entry:  "ui-taste",
			update: ports.LockEntryUpdate{FolderHash: hash, WebDigest: digest, SourceURL: webURL, UpdatedAt: at},
		},
		{
			name:   "web digest mixed with commit",
			data:   base,
			entry:  "ui-taste",
			update: ports.LockEntryUpdate{Commit: hash, WebDigest: digest, SourceURL: webURL, UpdatedAt: at},
		},
		{
			name:   "web digest without sourceUrl",
			data:   base,
			entry:  "ui-taste",
			update: ports.LockEntryUpdate{WebDigest: digest, UpdatedAt: at},
		},
		{
			name:   "sourceUrl without web digest",
			data:   base,
			entry:  "ui-taste",
			update: ports.LockEntryUpdate{SourceURL: webURL, UpdatedAt: at},
		},
		{
			name:   "web update without time",
			data:   base,
			entry:  "ui-taste",
			update: ports.LockEntryUpdate{WebDigest: digest, SourceURL: webURL},
		},
		{
			name:   "web update on GitHub entry",
			data:   base,
			entry:  "github-neighbor",
			update: ports.LockEntryUpdate{WebDigest: digest, SourceURL: webURL, UpdatedAt: at},
		},
		{
			name:   "web update on local entry",
			data:   base,
			entry:  "local-only",
			update: ports.LockEntryUpdate{WebDigest: digest, SourceURL: webURL, UpdatedAt: at},
		},
		{
			name:   "web update on entry without sourceType",
			data:   withNoSourceType,
			entry:  "bare",
			update: ports.LockEntryUpdate{WebDigest: digest, SourceURL: webURL, UpdatedAt: at},
		},
		{
			name:   "GitHub update on well-known entry",
			data:   base,
			entry:  "ui-taste",
			update: ports.LockEntryUpdate{FolderHash: hash, UpdatedAt: at},
		},
		{
			name:   "GitHub update on local entry",
			data:   base,
			entry:  "local-only",
			update: ports.LockEntryUpdate{FolderHash: hash, UpdatedAt: at},
		},
		{
			name:   "GitHub update on entry carrying wellKnownDigest",
			data:   withNoSourceType,
			entry:  "bare",
			update: ports.LockEntryUpdate{FolderHash: hash, UpdatedAt: at},
		},
		{
			name:   "web update on well-known entry with non-empty skillFolderHash",
			data:   withNonEmptyWebHash,
			entry:  "ui-taste",
			update: ports.LockEntryUpdate{WebDigest: digest, SourceURL: webURL, UpdatedAt: at},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, tt.data)
			if err := f.store.UpdateEntry(tt.entry, tt.update); !errors.Is(err, skillslock.ErrInvalidUpdate) {
				t.Errorf("error = %v, want ErrInvalidUpdate", err)
			}
			if got := f.content(t); !bytes.Equal(got, f.orig) || f.writes() != 0 {
				t.Errorf("lock changed:\n%s", got)
			}
		})
	}
}

func TestUpdateEntryWebMissingEntryIsNotFound(t *testing.T) {
	update := ports.LockEntryUpdate{
		WebDigest: "sha256:9999999999999999999999999999999999999999999999999999999999999999",
		SourceURL: "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
		UpdatedAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
	}
	t.Run("absent entry", func(t *testing.T) {
		f := newFixture(t, fixtureBytes(t, "lock-well-known.json"))
		if err := f.store.UpdateEntry("nope", update); !errors.Is(err, ports.ErrLockEntryNotFound) {
			t.Errorf("error = %v, want ErrLockEntryNotFound", err)
		}
		if got := f.content(t); !bytes.Equal(got, f.orig) || f.writes() != 0 {
			t.Errorf("lock changed:\n%s", got)
		}
	})
	t.Run("missing lock", func(t *testing.T) {
		f := newFixture(t, nil)
		if err := f.store.UpdateEntry("nope", update); !errors.Is(err, ports.ErrLockEntryNotFound) {
			t.Errorf("error = %v, want ErrLockEntryNotFound", err)
		}
		if ok, _ := f.files.Exists(f.path); ok || f.writes() != 0 {
			t.Error("UpdateEntry created the lock")
		}
	})
}
