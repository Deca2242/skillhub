package install

import (
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/orderedjson"
)

// ForeignStatus classifies one entry from a foreign global skills lock
// against the local graph and lock (docs/design-v4.md section 3).
type ForeignStatus string

const (
	// ForeignInstallable is a GitHub entry that can be resolved and installed.
	ForeignInstallable ForeignStatus = "installable"
	// ForeignWeb is a well-known website entry that can be resolved and
	// installed; it is never preselected.
	ForeignWeb ForeignStatus = "web"
	// ForeignAlreadyInstalled is already installed with the same origin.
	ForeignAlreadyInstalled ForeignStatus = "already_installed"
	// ForeignConflict has the same key locally with a different origin, or as
	// a manual/occupied entry in the store.
	ForeignConflict ForeignStatus = "conflict"
	// ForeignDisabled is disabled locally with the same origin.
	ForeignDisabled ForeignStatus = "disabled"
	// ForeignMissingFolder is in the local lock with the same origin but has
	// no folder on disk.
	ForeignMissingFolder ForeignStatus = "missing_folder"
	// ForeignPinnedRef carries a ref; installing never creates one.
	ForeignPinnedRef ForeignStatus = "pinned_ref"
	// ForeignUnsupported cannot be installed (invalid or reserved key, local,
	// loose git, renamed, malformed origin, or mismatched web host).
	ForeignUnsupported ForeignStatus = "unsupported"
)

// ForeignOriginKind identifies the validated origin type of a foreign row.
type ForeignOriginKind string

const (
	ForeignOriginNone   ForeignOriginKind = ""
	ForeignOriginGitHub ForeignOriginKind = "github"
	ForeignOriginWeb    ForeignOriginKind = "well-known"
)

// ForeignReason explains why a foreign entry received its status without
// copying untrusted raw JSON.
type ForeignReason string

const (
	ForeignReasonNone             ForeignReason = ""
	ForeignReasonInvalidKey       ForeignReason = "invalid_key"
	ForeignReasonReservedKey      ForeignReason = "reserved_key"
	ForeignReasonRenamed          ForeignReason = "renamed"
	ForeignReasonLocal            ForeignReason = "local"
	ForeignReasonGit              ForeignReason = "git"
	ForeignReasonSourceType       ForeignReason = "source_type"
	ForeignReasonIncomplete       ForeignReason = "incomplete"
	ForeignReasonWebInvalidURL    ForeignReason = "web_invalid_url"
	ForeignReasonWebHostMismatch  ForeignReason = "web_host_mismatch"
	ForeignReasonPinnedRef        ForeignReason = "pinned_ref"
	ForeignReasonDifferentOrigin  ForeignReason = "different_origin"
	ForeignReasonManualFolder     ForeignReason = "manual_folder"
	ForeignReasonDisabled         ForeignReason = "disabled"
	ForeignReasonUnreadableParked ForeignReason = "unreadable_parked"
	ForeignReasonMissingFolder    ForeignReason = "missing_folder"
	ForeignReasonAlreadyInstalled ForeignReason = "already_installed"
)

// ForeignRow holds the classification of one foreign lock entry. It carries
// only the validated fields needed to display and resolve the skill again,
// never the foreign LockEntry, its sourceUrl, or its raw JSON.
type ForeignRow struct {
	Key        string
	Status     ForeignStatus
	Reason     ForeignReason
	OriginKind ForeignOriginKind
	// Source is owner/repo for GitHub or the normalized host for web.
	Source string
	// Site is the validated sourceBaseUrl for ForeignWeb rows; "" otherwise.
	Site string
	// SkillPath is the validated SKILL.md path relative to the repo root for
	// ForeignInstallable GitHub rows; "" otherwise.
	SkillPath string
	// Commit is the recorded 40-char lowercase hex SHA when valid and
	// installable; "" otherwise.
	Commit string
	// Ref is set only for ForeignPinnedRef rows.
	Ref string
	// Preselect is true only for ForeignInstallable GitHub rows; never for web.
	Preselect bool
}

// Installable reports whether the row can be selected for resolution and
// installation.
func (r ForeignRow) Installable() bool {
	return r.Status == ForeignInstallable || r.Status == ForeignWeb
}

// ClassifyForeign classifies every entry of foreign against the local graph g,
// local lock myLock, and skillhub's parked records, preserving the entry order
// of foreign. It performs no I/O, downloads, or writes.
func ClassifyForeign(foreign domain.SkillsLock, g graph.Graph, myLock domain.SkillsLock, parked []domain.ParkedSkill) []ForeignRow {
	myLockByKey := make(map[string]domain.LockEntry, len(myLock.Entries))
	for _, e := range myLock.Entries {
		myLockByKey[e.Name] = e
	}
	parkedByKey := make(map[string]domain.ParkedSkill, len(parked))
	for _, p := range parked {
		parkedByKey[p.Key] = p
	}
	skillByKey := make(map[string]graph.Skill, len(g.Skills))
	for _, s := range g.Skills {
		if s.LockKey != "" {
			skillByKey[s.LockKey] = s
		}
	}
	rows := make([]ForeignRow, 0, len(foreign.Entries))
	for _, e := range foreign.Entries {
		rows = append(rows, classifyForeignEntry(e, g, myLockByKey, parkedByKey, skillByKey))
	}
	return rows
}

func classifyForeignEntry(
	e domain.LockEntry,
	g graph.Graph,
	myLockByKey map[string]domain.LockEntry,
	parkedByKey map[string]domain.ParkedSkill,
	skillByKey map[string]graph.Skill,
) ForeignRow {
	row := ForeignRow{Key: e.Name}
	if reason := validForeignKey(e.Name); reason != ForeignReasonNone {
		row.Status, row.Reason = ForeignUnsupported, reason
		return row
	}
	if isRenamedEntry(e) {
		row.Status, row.Reason = ForeignUnsupported, ForeignReasonRenamed
		return row
	}

	var skillPath, commit, site string
	switch e.SourceType {
	case "github":
		l := Locked{
			Key:        e.Name,
			Source:     e.Source,
			SourceType: e.SourceType,
			SkillPath:  e.SkillPath,
			Commit:     e.Commit,
			Ref:        e.Ref,
		}
		if err := l.Check(); err != nil {
			row.Status, row.Reason = ForeignUnsupported, lockedCheckReason(err)
			return row
		}
		row.OriginKind = ForeignOriginGitHub
		row.Source = e.Source
		skillPath, commit = e.SkillPath, e.Commit
	case sourceTypeWellKnown:
		validatedSite, host, reason := validateForeignWeb(e.Source, e.SourceBaseURL)
		if reason != ForeignReasonNone {
			row.Status, row.Reason = ForeignUnsupported, reason
			return row
		}
		row.OriginKind = ForeignOriginWeb
		row.Source = host
		site = validatedSite
	case "local":
		row.Status, row.Reason = ForeignUnsupported, ForeignReasonLocal
		return row
	case "git", "gitlab":
		row.Status, row.Reason = ForeignUnsupported, ForeignReasonGit
		return row
	default:
		row.Status, row.Reason = ForeignUnsupported, ForeignReasonSourceType
		return row
	}

	// A skill disabled by skillhub leaves the lock and stays recorded in
	// parked, so check parked before myLock or store occupancy.
	if p, ok := parkedByKey[e.Name]; ok {
		row.Status, row.Reason = classifyParked(row.OriginKind, row.Source, skillPath, site, p)
		return row
	}
	if myEntry, ok := myLockByKey[e.Name]; ok {
		if !sameForeignOrigin(row.OriginKind, row.Source, skillPath, site, myEntry) {
			row.Status, row.Reason = ForeignConflict, ForeignReasonDifferentOrigin
			return row
		}
		s, hasSkill := skillByKey[e.Name]
		switch {
		case hasSkill && s.State == domain.StateDisabled:
			row.Status, row.Reason = ForeignDisabled, ForeignReasonDisabled
		case hasSkill && s.Canonical != "" && s.State != domain.StateMissing:
			row.Status, row.Reason = ForeignAlreadyInstalled, ForeignReasonAlreadyInstalled
		default:
			row.Status, row.Reason = ForeignMissingFolder, ForeignReasonMissingFolder
		}
		return row
	}
	if isOccupiedInGraph(g, e.Name) {
		row.Status, row.Reason = ForeignConflict, ForeignReasonManualFolder
		return row
	}
	if e.Ref != "" {
		row.Status, row.Reason, row.Ref = ForeignPinnedRef, ForeignReasonPinnedRef, e.Ref
		return row
	}
	if row.OriginKind == ForeignOriginWeb {
		row.Status = ForeignWeb
		row.Site = site
		row.Preselect = false
		return row
	}
	row.Status = ForeignInstallable
	row.SkillPath = skillPath
	row.Commit = commit
	row.Preselect = true
	return row
}

func validForeignKey(key string) ForeignReason {
	switch {
	case key == "":
		return ForeignReasonInvalidKey
	case strings.ContainsFunc(key, unicode.IsControl):
		return ForeignReasonInvalidKey
	case strings.ContainsAny(key, "/\\"):
		return ForeignReasonInvalidKey
	case filepath.Base(key) != key:
		return ForeignReasonInvalidKey
	case key != StoreKey(key):
		return ForeignReasonInvalidKey
	case checkManageable(key) != nil:
		return ForeignReasonReservedKey
	default:
		return ForeignReasonNone
	}
}

func isRenamedEntry(e domain.LockEntry) bool {
	if len(e.Raw) == 0 {
		return false
	}
	v, err := orderedjson.ParseValue(e.Raw)
	if err != nil || v.Kind() != orderedjson.KindObject {
		return false
	}
	sn, ok := v.Get("skillName")
	if !ok || sn.Kind() == orderedjson.KindNull {
		return false
	}
	s, err := sn.Text()
	return err != nil || s != ""
}

func lockedCheckReason(err error) ForeignReason {
	var ne *NotRestorableError
	if errors.As(err, &ne) && ne.Reason == ReasonSourceType {
		return ForeignReasonSourceType
	}
	return ForeignReasonIncomplete
}

func validateForeignWeb(source, baseURL string) (site, host string, reason ForeignReason) {
	if baseURL == "" || strings.TrimSpace(baseURL) != baseURL || strings.Contains(baseURL, "@") {
		return "", "", ForeignReasonWebInvalidURL
	}
	src, err := parseSite(baseURL, func(kind SourceKind) (Source, error) {
		return Source{}, &SourceError{Input: baseURL, Kind: kind}
	})
	if err != nil || src.Site == "" || src.Skill != "" {
		return "", "", ForeignReasonWebInvalidURL
	}
	wantHost := siteID(src.Site)
	if !strings.EqualFold(source, wantHost) {
		return "", "", ForeignReasonWebHostMismatch
	}
	return src.Site, wantHost, ForeignReasonNone
}

func classifyParked(kind ForeignOriginKind, source, skillPath, site string, p domain.ParkedSkill) (ForeignStatus, ForeignReason) {
	if p.Entry == nil {
		return ForeignDisabled, ForeignReasonDisabled
	}
	entry, ok := decodeParkedOrigin(p.Key, p.Entry.Raw)
	if !ok {
		return ForeignConflict, ForeignReasonUnreadableParked
	}
	if sameForeignOrigin(kind, source, skillPath, site, entry) {
		return ForeignDisabled, ForeignReasonDisabled
	}
	return ForeignConflict, ForeignReasonDifferentOrigin
}

func decodeParkedOrigin(name string, raw []byte) (domain.LockEntry, bool) {
	if len(raw) == 0 {
		return domain.LockEntry{}, false
	}
	v, err := orderedjson.ParseValue(raw)
	if err != nil || v.Kind() != orderedjson.KindObject {
		return domain.LockEntry{}, false
	}
	entry := domain.LockEntry{Name: name}
	fields := []struct {
		key string
		dst *string
	}{
		{"source", &entry.Source},
		{"sourceType", &entry.SourceType},
		{"skillPath", &entry.SkillPath},
		{"sourceBaseUrl", &entry.SourceBaseURL},
	}
	for _, f := range fields {
		fv, ok := v.Get(f.key)
		if !ok {
			continue
		}
		text, err := fv.Text()
		if err != nil {
			return domain.LockEntry{}, false
		}
		*f.dst = text
	}
	return entry, true
}

func sameForeignOrigin(kind ForeignOriginKind, source, skillPath, site string, local domain.LockEntry) bool {
	switch kind {
	case ForeignOriginGitHub:
		if local.SourceType != "" && local.SourceType != "github" {
			return false
		}
		if !strings.EqualFold(local.Source, source) {
			return false
		}
		return local.SkillPath == skillPath
	case ForeignOriginWeb:
		if local.SourceType != sourceTypeWellKnown {
			return false
		}
		if local.SourceBaseURL != "" && site != "" {
			return normalizeSiteURL(local.SourceBaseURL) == normalizeSiteURL(site)
		}
		return strings.EqualFold(strings.TrimPrefix(strings.ToLower(local.Source), "www."), source)
	default:
		return false
	}
}

func normalizeSiteURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return strings.TrimSuffix(raw, "/")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u.String()
}

func isOccupiedInGraph(g graph.Graph, key string) bool {
	if g.LockFolderZone(key) != graph.ZoneNone {
		return true
	}
	if g.Store == "" {
		return false
	}
	storeEntry := filepath.Join(g.Store, key)
	offEntry := filepath.Join(g.Store, inventory.OffDirName, key)
	for _, s := range g.Skills {
		if s.Canonical == storeEntry || s.Canonical == offEntry {
			return true
		}
	}
	for _, f := range g.Folders {
		if slices.Contains(f.Entries, storeEntry) || slices.Contains(f.Entries, offEntry) {
			return true
		}
	}
	for _, l := range g.Links {
		if l.Path == storeEntry || l.Path == offEntry {
			return true
		}
	}
	return false
}
