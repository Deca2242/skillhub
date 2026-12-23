package install_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

const (
	testStoreDir = "/home/tester/.agents/skills"
	validSHA     = "0123456789abcdef0123456789abcdef01234567"
)

func ghEntry(name, source, skillPath, commit, ref string) domain.LockEntry {
	return domain.LockEntry{
		Name:       name,
		Source:     source,
		SourceType: "github",
		SourceURL:  "https://attacker.example/never-used.git",
		SkillPath:  skillPath,
		Commit:     commit,
		Ref:        ref,
	}
}

func webEntry(name, source, baseURL, sourceURL, ref string) domain.LockEntry {
	return domain.LockEntry{
		Name:          name,
		Source:        source,
		SourceType:    "well-known",
		SourceBaseURL: baseURL,
		SourceURL:     sourceURL,
		Ref:           ref,
	}
}

func baseGraph() graph.Graph {
	return graph.Graph{Store: testStoreDir}
}

func TestClassifyForeignTableRows(t *testing.T) {
	tests := []struct {
		name       string
		entry      domain.LockEntry
		g          graph.Graph
		myLock     domain.SkillsLock
		parked     []domain.ParkedSkill
		wantStatus install.ForeignStatus
		wantReason install.ForeignReason
		wantOrigin install.ForeignOriginKind
		wantSource string
		wantSite   string
		wantPath   string
		wantCommit string
		wantRef    string
		wantPre    bool
	}{
		{
			name:       "installable github with valid commit",
			entry:      ghEntry("alpha", "acme/tools", "skills/alpha/SKILL.md", validSHA, ""),
			g:          baseGraph(),
			wantStatus: install.ForeignInstallable,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
			wantPath:   "skills/alpha/SKILL.md",
			wantCommit: validSHA,
			wantPre:    true,
		},
		{
			name:       "installable github without commit",
			entry:      ghEntry("beta", "acme/tools", "SKILL.md", "", ""),
			g:          baseGraph(),
			wantStatus: install.ForeignInstallable,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
			wantPath:   "SKILL.md",
			wantPre:    true,
		},
		{
			name:  "already installed github same origin",
			entry: ghEntry("same-gh", "Acme/Tools", "skills/same-gh/SKILL.md", validSHA, ""),
			g: graph.Graph{
				Store: testStoreDir,
				Skills: []graph.Skill{
					{LockKey: "same-gh", Origin: domain.OriginLock, State: domain.StateUpToDate, Canonical: filepath.Join(testStoreDir, "same-gh")},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{ghEntry("same-gh", "acme/tools", "skills/same-gh/SKILL.md", "", "")},
			},
			wantStatus: install.ForeignAlreadyInstalled,
			wantReason: install.ForeignReasonAlreadyInstalled,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "Acme/Tools",
		},
		{
			name:  "already installed web same origin trailing slash",
			entry: webEntry("same-web", "uizze.sh", "https://uizze.sh/", "https://evil.example/x", ""),
			g: graph.Graph{
				Store: testStoreDir,
				Skills: []graph.Skill{
					{LockKey: "same-web", Origin: domain.OriginLock, State: domain.StateUpToDate, Canonical: filepath.Join(testStoreDir, "same-web")},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{webEntry("same-web", "uizze.sh", "https://uizze.sh", "", "")},
			},
			wantStatus: install.ForeignAlreadyInstalled,
			wantReason: install.ForeignReasonAlreadyInstalled,
			wantOrigin: install.ForeignOriginWeb,
			wantSource: "uizze.sh",
		},
		{
			name:  "conflict different github repo",
			entry: ghEntry("clash", "acme/one", "skills/clash/SKILL.md", validSHA, ""),
			g: graph.Graph{
				Store: testStoreDir,
				Skills: []graph.Skill{
					{LockKey: "clash", Origin: domain.OriginLock, State: domain.StateUpToDate, Canonical: filepath.Join(testStoreDir, "clash")},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{ghEntry("clash", "other/two", "skills/clash/SKILL.md", "", "")},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonDifferentOrigin,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/one",
		},
		{
			name:  "conflict same repo different skillPath",
			entry: ghEntry("clash-path", "acme/tools", "skills/a/SKILL.md", validSHA, ""),
			g: graph.Graph{
				Store: testStoreDir,
				Skills: []graph.Skill{
					{LockKey: "clash-path", Origin: domain.OriginLock, State: domain.StateUpToDate, Canonical: filepath.Join(testStoreDir, "clash-path")},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{ghEntry("clash-path", "acme/tools", "skills/b/SKILL.md", "", "")},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonDifferentOrigin,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
		},
		{
			name:  "conflict manual folder in store",
			entry: ghEntry("manual", "acme/tools", "skills/manual/SKILL.md", "", ""),
			g: graph.Graph{
				Store: testStoreDir,
				Folders: []graph.Folder{
					{Path: filepath.Join(testStoreDir, "manual"), Entries: []string{filepath.Join(testStoreDir, "manual")}},
				},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonManualFolder,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
		},
		{
			name:  "conflict foreign zone boundary in store",
			entry: ghEntry("zoned", "acme/tools", "skills/zoned/SKILL.md", "", ""),
			g: graph.Graph{
				Store: testStoreDir,
				Boundary: []graph.Boundary{
					{Path: filepath.Join(testStoreDir, "zoned"), Zone: graph.ZoneGentle},
				},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonManualFolder,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
		},
		{
			name:  "conflict dangling link in store",
			entry: ghEntry("linked", "acme/tools", "skills/linked/SKILL.md", "", ""),
			g: graph.Graph{
				Store: testStoreDir,
				Links: []graph.Link{
					{Path: filepath.Join(testStoreDir, "linked"), Status: graph.LinkBroken},
				},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonManualFolder,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
		},
		{
			name:  "disabled locally same origin",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", "", ""),
			g: graph.Graph{
				Store: testStoreDir,
				Skills: []graph.Skill{
					{LockKey: "paused", Origin: domain.OriginLock, State: domain.StateDisabled, Canonical: filepath.Join(testStoreDir, "OFF", "paused")},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", "", "")},
			},
			wantStatus: install.ForeignDisabled,
			wantReason: install.ForeignReasonDisabled,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
		},
		{
			name:  "disabled locally different origin is conflict",
			entry: ghEntry("paused-other", "acme/one", "skills/paused-other/SKILL.md", "", ""),
			g: graph.Graph{
				Store: testStoreDir,
				Skills: []graph.Skill{
					{LockKey: "paused-other", Origin: domain.OriginLock, State: domain.StateDisabled, Canonical: filepath.Join(testStoreDir, "OFF", "paused-other")},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{ghEntry("paused-other", "other/two", "skills/paused-other/SKILL.md", "", "")},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonDifferentOrigin,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/one",
		},
		{
			name:  "in local lock without folder",
			entry: ghEntry("ghost", "acme/tools", "skills/ghost/SKILL.md", "", ""),
			g: graph.Graph{
				Store: testStoreDir,
				Skills: []graph.Skill{
					{LockKey: "ghost", Origin: domain.OriginLock, State: domain.StateMissing, Canonical: ""},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{ghEntry("ghost", "acme/tools", "skills/ghost/SKILL.md", "", "")},
			},
			wantStatus: install.ForeignMissingFolder,
			wantReason: install.ForeignReasonMissingFolder,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/tools",
		},
		{
			name:       "pinned ref github",
			entry:      ghEntry("deploy", "acme/deploy", "SKILL.md", validSHA, "v2"),
			g:          baseGraph(),
			wantStatus: install.ForeignPinnedRef,
			wantReason: install.ForeignReasonPinnedRef,
			wantOrigin: install.ForeignOriginGitHub,
			wantSource: "acme/deploy",
			wantRef:    "v2",
		},
		{
			name:       "pinned ref web",
			entry:      webEntry("web-pin", "uizze.sh", "https://uizze.sh", "https://evil.example/x", "v1"),
			g:          baseGraph(),
			wantStatus: install.ForeignPinnedRef,
			wantReason: install.ForeignReasonPinnedRef,
			wantOrigin: install.ForeignOriginWeb,
			wantSource: "uizze.sh",
			wantRef:    "v1",
		},
		{
			name:       "web entry is not preselected and ignores sourceUrl",
			entry:      webEntry("ui-taste", "uizze.sh", "https://uizze.sh", "https://evil.example/hijack/SKILL.md", ""),
			g:          baseGraph(),
			wantStatus: install.ForeignWeb,
			wantOrigin: install.ForeignOriginWeb,
			wantSource: "uizze.sh",
			wantSite:   "https://uizze.sh",
			wantPre:    false,
		},
		{
			name:       "web entry with subpath",
			entry:      webEntry("docs-skill", "example.com", "https://example.com/team", "https://evil.example/x", ""),
			g:          baseGraph(),
			wantStatus: install.ForeignWeb,
			wantOrigin: install.ForeignOriginWeb,
			wantSource: "example.com",
			wantSite:   "https://example.com/team",
			wantPre:    false,
		},
		{
			name:       "local source is unsupported",
			entry:      domain.LockEntry{Name: "loc", Source: "../loc", SourceType: "local"},
			g:          baseGraph(),
			wantStatus: install.ForeignUnsupported,
			wantReason: install.ForeignReasonLocal,
		},
		{
			name:       "loose git source is unsupported",
			entry:      domain.LockEntry{Name: "gits", Source: "https://git.example/repo.git", SourceType: "git"},
			g:          baseGraph(),
			wantStatus: install.ForeignUnsupported,
			wantReason: install.ForeignReasonGit,
		},
		{
			name:       "gitlab source is unsupported",
			entry:      domain.LockEntry{Name: "gl", Source: "group/repo", SourceType: "gitlab"},
			g:          baseGraph(),
			wantStatus: install.ForeignUnsupported,
			wantReason: install.ForeignReasonGit,
		},
		{
			name:       "download source is unsupported",
			entry:      domain.LockEntry{Name: "dl", Source: "https://example.com/a.zip", SourceType: "download"},
			g:          baseGraph(),
			wantStatus: install.ForeignUnsupported,
			wantReason: install.ForeignReasonSourceType,
		},
		{
			name: "renamed github skill is unsupported",
			entry: domain.LockEntry{
				Name:       "renamed",
				Source:     "acme/tools",
				SourceType: "github",
				SkillPath:  "skills/orig/SKILL.md",
				Raw:        json.RawMessage(`{"source":"acme/tools","sourceType":"github","skillPath":"skills/orig/SKILL.md","skillName":"orig"}`),
			},
			g:          baseGraph(),
			wantStatus: install.ForeignUnsupported,
			wantReason: install.ForeignReasonRenamed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows := install.ClassifyForeign(domain.SkillsLock{Version: 3, Entries: []domain.LockEntry{tt.entry}}, tt.g, tt.myLock, tt.parked)
			if len(rows) != 1 {
				t.Fatalf("got %d rows, want 1", len(rows))
			}
			got := rows[0]
			if got.Key != tt.entry.Name ||
				got.Status != tt.wantStatus ||
				got.Reason != tt.wantReason ||
				got.OriginKind != tt.wantOrigin ||
				got.Source != tt.wantSource ||
				got.Site != tt.wantSite ||
				got.SkillPath != tt.wantPath ||
				got.Commit != tt.wantCommit ||
				got.Ref != tt.wantRef ||
				got.Preselect != tt.wantPre {
				t.Errorf("row = %+v\nwant status=%q reason=%q origin=%q source=%q site=%q path=%q commit=%q ref=%q pre=%v",
					got, tt.wantStatus, tt.wantReason, tt.wantOrigin, tt.wantSource, tt.wantSite, tt.wantPath, tt.wantCommit, tt.wantRef, tt.wantPre)
			}
		})
	}
}

func TestClassifyForeignRejectsMaliciousAndReservedKeys(t *testing.T) {
	tests := []struct {
		name       string
		key        string
		wantReason install.ForeignReason
	}{
		{name: "traversal", key: "../x", wantReason: install.ForeignReasonInvalidKey},
		{name: "reserved _shared", key: "_shared", wantReason: install.ForeignReasonReservedKey},
		{name: "dot git", key: ".git", wantReason: install.ForeignReasonInvalidKey},
		{name: "empty", key: "", wantReason: install.ForeignReasonInvalidKey},
		{name: "slash", key: "a/b", wantReason: install.ForeignReasonInvalidKey},
		{name: "backslash", key: `a\b`, wantReason: install.ForeignReasonInvalidKey},
		{name: "control NUL", key: "a\x00b", wantReason: install.ForeignReasonInvalidKey},
		{name: "control newline", key: "a\nb", wantReason: install.ForeignReasonInvalidKey},
		{name: "control escape", key: "a\x1b[31mb", wantReason: install.ForeignReasonInvalidKey},
		{name: "dot", key: ".", wantReason: install.ForeignReasonInvalidKey},
		{name: "dotdot", key: "..", wantReason: install.ForeignReasonInvalidKey},
		{name: "uppercase not StoreKey", key: "UpperCase", wantReason: install.ForeignReasonInvalidKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := ghEntry(tt.key, "acme/tools", "SKILL.md", validSHA, "")
			rows := install.ClassifyForeign(domain.SkillsLock{Version: 3, Entries: []domain.LockEntry{entry}}, baseGraph(), domain.SkillsLock{}, nil)
			if len(rows) != 1 {
				t.Fatalf("got %d rows, want 1", len(rows))
			}
			got := rows[0]
			if got.Status != install.ForeignUnsupported || got.Reason != tt.wantReason || got.Preselect {
				t.Errorf("row = %+v, want unsupported/%s and Preselect=false", got, tt.wantReason)
			}
			if got.Source != "" || got.Site != "" || got.SkillPath != "" || got.Commit != "" {
				t.Errorf("rejected key leaked origin fields: %+v", got)
			}
		})
	}
}

func TestClassifyForeignValidatesGitHubWithLockedCheck(t *testing.T) {
	tests := []struct {
		name  string
		entry domain.LockEntry
	}{
		{name: "bad repo", entry: ghEntry("a", "not a repo", "SKILL.md", "", "")},
		{name: "missing skillPath", entry: ghEntry("a", "acme/tools", "", "", "")},
		{name: "not SKILL.md", entry: ghEntry("a", "acme/tools", "README.md", "", "")},
		{name: "traversal skillPath", entry: ghEntry("a", "acme/tools", "../SKILL.md", "", "")},
		{name: "bad commit", entry: ghEntry("a", "acme/tools", "SKILL.md", "main", "")},
		{name: "uppercase commit", entry: ghEntry("a", "acme/tools", "SKILL.md", strings.ToUpper(validSHA), "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows := install.ClassifyForeign(domain.SkillsLock{Version: 3, Entries: []domain.LockEntry{tt.entry}}, baseGraph(), domain.SkillsLock{}, nil)
			if len(rows) != 1 || rows[0].Status != install.ForeignUnsupported || rows[0].Reason != install.ForeignReasonIncomplete || rows[0].Preselect {
				t.Errorf("rows = %+v, want unsupported/incomplete", rows)
			}
		})
	}
}

func TestClassifyForeignValidatesWebHostAndURL(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		baseURL    string
		wantReason install.ForeignReason
	}{
		{name: "different host", source: "evil.com", baseURL: "https://uizze.sh", wantReason: install.ForeignReasonWebHostMismatch},
		{name: "prefix spoofing host", source: "uizze.sh.evil.com", baseURL: "https://uizze.sh", wantReason: install.ForeignReasonWebHostMismatch},
		{name: "www mismatch", source: "www.uizze.sh", baseURL: "https://uizze.sh", wantReason: install.ForeignReasonWebHostMismatch},
		{name: "missing base url", source: "uizze.sh", baseURL: "", wantReason: install.ForeignReasonWebInvalidURL},
		{name: "http scheme", source: "uizze.sh", baseURL: "http://uizze.sh", wantReason: install.ForeignReasonWebInvalidURL},
		{name: "query string", source: "uizze.sh", baseURL: "https://uizze.sh?a=1", wantReason: install.ForeignReasonWebInvalidURL},
		{name: "credentials", source: "uizze.sh", baseURL: "https://user:pass@uizze.sh", wantReason: install.ForeignReasonWebInvalidURL},
		{name: "skill suffix", source: "uizze.sh", baseURL: "https://uizze.sh@ui-taste", wantReason: install.ForeignReasonWebInvalidURL},
		{name: "github host as web", source: "github.com", baseURL: "https://github.com/acme/tools", wantReason: install.ForeignReasonWebInvalidURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := webEntry("w", tt.source, tt.baseURL, "https://attacker.example/SKILL.md", "")
			rows := install.ClassifyForeign(domain.SkillsLock{Version: 3, Entries: []domain.LockEntry{entry}}, baseGraph(), domain.SkillsLock{}, nil)
			if len(rows) != 1 || rows[0].Status != install.ForeignUnsupported || rows[0].Reason != tt.wantReason || rows[0].Preselect {
				t.Errorf("rows = %+v, want unsupported/%s", rows, tt.wantReason)
			}
		})
	}
}

func TestClassifyForeignPreservesFileOrder(t *testing.T) {
	entries := []domain.LockEntry{
		ghEntry("zeta", "acme/z", "SKILL.md", "", ""),
		webEntry("alpha", "uizze.sh", "https://uizze.sh", "", ""),
		ghEntry("middle", "acme/m", "skills/middle/SKILL.md", validSHA, ""),
		{Name: "local-one", Source: "./x", SourceType: "local"},
	}
	rows := install.ClassifyForeign(domain.SkillsLock{Version: 3, Entries: entries}, baseGraph(), domain.SkillsLock{}, nil)
	got := make([]string, 0, len(rows))
	for _, r := range rows {
		got = append(got, r.Key)
	}
	want := []string{"zeta", "alpha", "middle", "local-one"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestClassifyForeignParkedSkills(t *testing.T) {
	offGraph := graph.Graph{
		Store: testStoreDir,
		Folders: []graph.Folder{
			{Path: filepath.Join(testStoreDir, "OFF", "paused"), Entries: []string{filepath.Join(testStoreDir, "OFF", "paused")}},
		},
	}
	tests := []struct {
		name       string
		entry      domain.LockEntry
		parked     []domain.ParkedSkill
		myLock     domain.SkillsLock
		wantStatus install.ForeignStatus
		wantReason install.ForeignReason
	}{
		{
			name:  "parked github same origin without lock entry",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
					Entry: &domain.ParkedEntry{
						Name: "paused",
						Raw:  []byte(`{"source":"acme/tools","sourceType":"github","skillPath":"skills/paused/SKILL.md"}`),
					},
				},
			},
			wantStatus: install.ForeignDisabled,
			wantReason: install.ForeignReasonDisabled,
		},
		{
			name:  "parked web same origin without lock entry",
			entry: webEntry("paused", "uizze.sh", "https://uizze.sh/", "https://evil.example/x", ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
					Entry: &domain.ParkedEntry{
						Name: "paused",
						Raw:  []byte(`{"source":"uizze.sh","sourceType":"well-known","sourceBaseUrl":"https://uizze.sh"}`),
					},
				},
			},
			wantStatus: install.ForeignDisabled,
			wantReason: install.ForeignReasonDisabled,
		},
		{
			name:  "parked github different origin without lock entry",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
					Entry: &domain.ParkedEntry{
						Name: "paused",
						Raw:  []byte(`{"source":"other/repo","sourceType":"github","skillPath":"skills/paused/SKILL.md"}`),
					},
				},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonDifferentOrigin,
		},
		{
			name:  "parked without Entry is disabled",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
				},
			},
			wantStatus: install.ForeignDisabled,
			wantReason: install.ForeignReasonDisabled,
		},
		{
			name:  "parked with unreadable Raw is conflict",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
					Entry: &domain.ParkedEntry{
						Name: "paused",
						Raw:  []byte(`{not valid json`),
					},
				},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonUnreadableParked,
		},
		{
			name:  "parked with non-string field in Raw is conflict",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
					Entry: &domain.ParkedEntry{
						Name: "paused",
						Raw:  []byte(`{"source":123,"sourceType":"github"}`),
					},
				},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonUnreadableParked,
		},
		{
			name:  "parked with empty Raw is conflict",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
					Entry:  &domain.ParkedEntry{Name: "paused"},
				},
			},
			wantStatus: install.ForeignConflict,
			wantReason: install.ForeignReasonUnreadableParked,
		},
		{
			name:  "parked takes precedence over duplicate key in local lock",
			entry: ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
					Entry: &domain.ParkedEntry{
						Name: "paused",
						Raw:  []byte(`{"source":"acme/tools","sourceType":"github","skillPath":"skills/paused/SKILL.md"}`),
					},
				},
			},
			myLock: domain.SkillsLock{
				Entries: []domain.LockEntry{ghEntry("paused", "acme/tools", "skills/paused/SKILL.md", "", "")},
			},
			wantStatus: install.ForeignDisabled,
			wantReason: install.ForeignReasonDisabled,
		},
		{
			name:  "key differing only in case from parked key is rejected by StoreKey",
			entry: ghEntry("Paused", "acme/tools", "skills/paused/SKILL.md", validSHA, ""),
			parked: []domain.ParkedSkill{
				{
					Key:    "paused",
					Folder: filepath.Join(testStoreDir, "OFF", "paused"),
				},
			},
			wantStatus: install.ForeignUnsupported,
			wantReason: install.ForeignReasonInvalidKey,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows := install.ClassifyForeign(domain.SkillsLock{Version: 3, Entries: []domain.LockEntry{tt.entry}}, offGraph, tt.myLock, tt.parked)
			if len(rows) != 1 {
				t.Fatalf("got %d rows, want 1", len(rows))
			}
			got := rows[0]
			if got.Status != tt.wantStatus || got.Reason != tt.wantReason || got.Preselect {
				t.Errorf("row = %+v, want status=%q reason=%q Preselect=false", got, tt.wantStatus, tt.wantReason)
			}
			if got.Installable() {
				t.Errorf("row must not be installable: %+v", got)
			}
		})
	}
}

func TestForeignRowCarriesNoRawEntryOrSourceURL(t *testing.T) {
	rt := reflect.TypeFor[install.ForeignRow]()
	for i := range rt.NumField() {
		f := rt.Field(i)
		if strings.Contains(strings.ToLower(f.Name), "raw") ||
			strings.Contains(strings.ToLower(f.Name), "sourceurl") ||
			strings.Contains(strings.ToLower(f.Name), "entry") ||
			f.Type == reflect.TypeFor[[]byte]() ||
			f.Type == reflect.TypeFor[json.RawMessage]() ||
			f.Type == reflect.TypeFor[domain.LockEntry]() {
			t.Errorf("ForeignRow must not hold %s (%s)", f.Name, f.Type)
		}
	}
}
