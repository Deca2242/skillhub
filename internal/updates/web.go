package updates

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/staging"
)

var (
	// ErrNoWebDigest reports a website skill whose lock entry records no
	// sha256 wellKnownDigest, so no version can be compared with it.
	ErrNoWebDigest = errors.New("the lock entry records no digest of the website's skill")
	// ErrNoWebSite reports a website skill whose lock entry records no
	// sourceBaseUrl.
	ErrNoWebSite = errors.New("the lock entry records no website address")
)

// WebOrigin reads the skills published on websites. The flow consumes it;
// manage/install implements it. A nil Deps.Web leaves website skills
// unchecked.
type WebOrigin interface {
	// Open reads the index of site, once, for a lock entry whose source is
	// source. A site that does not match the source, cannot be reached or
	// publishes no valid index is an error.
	Open(ctx context.Context, site, source string) (WebSite, error)
	// Installed reports whether files, the content of an installed folder by
	// slash path, is what digest names.
	Installed(digest string, files map[string][]byte) bool
}

// WebSite is one site's index.
type WebSite interface {
	// Lookup reports what the index says of the skill name, downloading
	// nothing; false means the index no longer lists it.
	Lookup(name string) (WebSkill, bool)
	// Download downloads and validates the files of the skill name, by slash
	// path; the returned digest is the one of those files.
	Download(ctx context.Context, name string) (WebSkill, map[string][]byte, error)
}

// WebSkill is one skill as its site publishes it.
type WebSkill struct {
	// Digest is the lock entry's wellKnownDigest of this version; Lookup
	// leaves it empty when only the files tell (the old index format).
	Digest string
	// SourceURL is the lock entry's sourceUrl of this version.
	SourceURL string
}

// webDigestRE is the form of a wellKnownDigest.
var webDigestRE = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// webItem is one website skill to check.
type webItem struct {
	entry  domain.LockEntry
	folder string
}

// webGroup is the lock entries of one website; they share one index.
type webGroup struct {
	site, source string
	items        []webItem
}

func (g *webGroup) targets() []string {
	out := make([]string, len(g.items))
	for i, it := range g.items {
		out[i] = domain.LockID(it.entry.Name)
	}
	return out
}

// WebEligible returns why a website entry cannot be compared with its site,
// ErrNoWebDigest or ErrNoWebSite, or nil. Deps.Web is not looked at.
func WebEligible(e domain.LockEntry) error {
	switch {
	case !webDigestRE.MatchString(e.WellKnownDigest):
		return ErrNoWebDigest
	case e.SourceBaseURL == "":
		return ErrNoWebSite
	}
	return nil
}

// addWebItem files it under its site's group.
func addWebItem(groups []*webGroup, it webItem) []*webGroup {
	site := strings.TrimRight(it.entry.SourceBaseURL, "/")
	i := slices.IndexFunc(groups, func(g *webGroup) bool { return g.site == site && g.source == it.entry.Source })
	if i < 0 {
		groups = append(groups, &webGroup{site: site, source: it.entry.Source})
		i = len(groups) - 1
	}
	groups[i].items = append(groups[i].items, it)
	return groups
}

// checkWebGroup reads the index of one website and checks its entries.
func (r *checkRun) checkWebGroup(ctx context.Context, g *webGroup) groupOutcome {
	site, err := r.s.d.Web.Open(ctx, g.site, g.source)
	if err != nil {
		return failedTargets(g.targets(), fmt.Errorf("read the index of %s: %w", g.site, err))
	}
	actions := make([]checkAction, len(g.items))
	for i, it := range g.items {
		actions[i] = r.evaluateWeb(ctx, site, it)
	}
	return groupOutcome{actions: actions}
}

// evaluateWeb compares one website entry with its site and stages a
// candidate when needed. The files are downloaded only when the index cannot
// tell that nothing changed.
func (r *checkRun) evaluateWeb(ctx context.Context, site WebSite, it webItem) checkAction {
	e := it.entry
	tgt := domain.LockID(e.Name)
	failed := func(err error) checkAction {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckFailed, Err: err}}
	}
	upToDate := checkAction{check: TargetCheck{Target: tgt, Outcome: CheckUpToDate}, supersede: true}
	remote, ok := site.Lookup(e.Name)
	if !ok {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckUpToDate, RemovedUpstream: true}}
	}
	if remote.Digest == e.WellKnownDigest {
		return upToDate
	}
	installed, err := r.s.d.HashDir(it.folder)
	if err != nil {
		return failed(fmt.Errorf("hash the installed folder: %w", err))
	}
	if remote.Digest != "" {
		if act, ok := r.reuseWeb(it, installed.SHA, remote); ok {
			return act
		}
	}
	got, files, err := site.Download(ctx, e.Name)
	if err != nil {
		return failed(fmt.Errorf("download %s: %w", e.Name, err))
	}
	if got.Digest == e.WellKnownDigest {
		return upToDate
	}
	if remote.Digest == "" {
		if act, ok := r.reuseWeb(it, installed.SHA, got); ok {
			return act
		}
	}
	modified, err := r.s.webModified(it.folder, installed, e.WellKnownDigest)
	if err != nil {
		return failed(err)
	}

	id := r.newCandidateID(tgt, got.Digest, installed.SHA)
	upstream, err := r.s.hashDownload(id, files)
	if err != nil {
		return failed(err)
	}
	if slices.ContainsFunc(r.snapshot.Skips, func(sk domain.Skip) bool { return sk.Target == tgt && sk.ToSHA == upstream.SHA }) {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckSkipped}, supersede: true}
	}
	// FromSHA is what the folder was installed as, which differs from
	// InstalledSHAAtStage only when the user edited it. A website publishes
	// no tree, so an edited folder records the lock's digest there. Apply
	// compares the digests of Web with the lock, never either SHA with its
	// empty skillFolderHash.
	from := installed.SHA
	if modified {
		from = e.WellKnownDigest
	}
	c := domain.UpdateCandidate{
		ID:                  id,
		Target:              tgt,
		Skills:              []string{tgt},
		FromSHA:             from,
		InstalledSHAAtStage: installed.SHA,
		ToSHA:               upstream.SHA,
		FirstSeenAt:         r.now,
		State:               domain.CandidatePending,
		Web:                 &domain.WebUpdate{FromDigest: e.WellKnownDigest, ToDigest: got.Digest, SourceURL: got.SourceURL},
	}
	st := stager{s: r.s, ctx: ctx, blobs: newMemBlobs(files), folder: it.folder, installed: installed}
	return r.stageLock(st, c, upstream.Nodes, entryMeta(e))
}

// reuseWeb returns the open candidate of it that already holds remote over
// the installed folder.
func (r *checkRun) reuseWeb(it webItem, installedSHA string, remote WebSkill) (checkAction, bool) {
	tgt := domain.LockID(it.entry.Name)
	want := domain.WebUpdate{FromDigest: it.entry.WellKnownDigest, ToDigest: remote.Digest, SourceURL: remote.SourceURL}
	for _, c := range r.snapshot.Candidates {
		if c.Target != tgt || !isOpen(c) || c.Web == nil || *c.Web != want || c.InstalledSHAAtStage != installedSHA {
			continue
		}
		if act, ok := r.reuseStaged(c, entryMeta(it.entry)); ok {
			return act, true
		}
	}
	return checkAction{}, false
}

// webModified reports whether the installed folder is no longer what digest
// names. Downloads are plain files of mode 0644, so anything else is an
// edit, and so is a folder larger than any skill.
func (s *Service) webModified(folder string, installed treehash.Tree, digest string) (bool, error) {
	files := map[string][]byte{}
	var size int64
	for _, n := range installed.Nodes {
		if n.IsTree() {
			continue
		}
		if size += n.Size; n.Mode != treehash.ModeFile || size > staging.MaxBytes {
			return true, nil
		}
		data, err := s.d.Files.ReadFile(filepath.Join(folder, filepath.FromSlash(n.Path)))
		if err != nil {
			return false, fmt.Errorf("read the installed %s: %w", n.Path, err)
		}
		files[n.Path] = data
	}
	return !s.d.Web.Installed(digest, files), nil
}

// hashDownload returns the tree the downloaded files make, which no site
// publishes: it writes them to a scratch folder of the staging directory,
// hashes it and removes it.
func (s *Service) hashDownload(id string, files map[string][]byte) (treehash.Tree, error) {
	nodes := make([]treehash.Node, 0, len(files))
	for p, data := range files {
		nodes = append(nodes, treehash.Node{Path: p, Mode: treehash.ModeFile, Size: int64(len(data))})
	}
	if err := staging.CheckNodes(nodes); err != nil {
		return treehash.Tree{}, err
	}
	dir := filepath.Join(s.d.Paths.StagingDir(), id+".download")
	defer func() { _ = s.d.Files.RemoveTree(dir) }() //nolint:errcheck // staging is a disposable cache.
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if err := s.d.Files.WriteFileAtomic(filepath.Join(dir, filepath.FromSlash(p)), files[p], 0o644); err != nil {
			return treehash.Tree{}, fmt.Errorf("write %s: %w", p, err)
		}
	}
	tree, err := s.d.HashDir(dir)
	if err != nil {
		return treehash.Tree{}, fmt.Errorf("hash the download: %w", err)
	}
	return tree, nil
}

// memBlobs serves downloaded files by blob SHA.
type memBlobs map[string][]byte

func newMemBlobs(files map[string][]byte) memBlobs {
	m := memBlobs{}
	for _, data := range files {
		m[treehash.BlobSHA(data)] = data
	}
	return m
}

// Blob implements staging.Blobs.
func (m memBlobs) Blob(_ context.Context, _, sha string) ([]byte, error) {
	data, ok := m[sha]
	if !ok {
		return nil, fmt.Errorf("blob %s was not downloaded", sha)
	}
	return data, nil
}
