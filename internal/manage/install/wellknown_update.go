package install

import (
	"context"
	"fmt"
	"slices"

	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/updates"
)

// WebOrigin is updates.WebOrigin over the well-known provider of this
// package: the same index, downloads, limits and digests as an install.
type WebOrigin struct {
	Web ports.HTTPSFetcher
}

var _ updates.WebOrigin = WebOrigin{}

// Open implements updates.WebOrigin. The lock is a file anyone can edit, so
// its sourceBaseUrl is requested only when it is a website source whose host
// is the entry's source; anything else is ErrUnsafeFile.
func (o WebOrigin) Open(ctx context.Context, site, source string) (updates.WebSite, error) {
	checked, _, reason := validateForeignWeb(source, site)
	if reason != ForeignReasonNone {
		return nil, fmt.Errorf("%q is not the website of %q: %w", site, source, ErrUnsafeFile)
	}
	idx, err := FetchIndex(ctx, o.Web, checked)
	if err != nil {
		return nil, err
	}
	return webSite{resolver: WebResolver(o), idx: idx, url: checked}, nil
}

// Installed implements updates.WebOrigin. It is true when digest is the old
// format's digest of files, or the digest of an artifact that is their only
// SKILL.md. That artifact may have been published with the byte order mark
// the installed file lost (skillText).
func (o WebOrigin) Installed(digest string, files map[string][]byte) bool {
	md, ok := files[skillFile]
	if !ok {
		return false
	}
	if legacyDigest(files) == digest {
		return true
	}
	return len(files) == 1 &&
		(bytesDigest(md) == digest || bytesDigest(slices.Concat([]byte(byteOrderMark), md)) == digest)
}

// webSite is one index, already read.
type webSite struct {
	resolver WebResolver
	idx      WebIndex
	url      string
}

func (s webSite) entry(name string) (WebEntry, error) {
	return pickEntry(s.idx, Source{Site: s.url, Skill: name})
}

// Lookup implements updates.WebSite.
func (s webSite) Lookup(name string) (updates.WebSkill, bool) {
	e, err := s.entry(name)
	if err != nil {
		return updates.WebSkill{}, false
	}
	if e.Type == "" {
		return updates.WebSkill{SourceURL: legacyURL(s.idx, e)}, true
	}
	return updates.WebSkill{Digest: e.Digest, SourceURL: e.URL}, true
}

// Download implements updates.WebSite.
func (s webSite) Download(ctx context.Context, name string) (updates.WebSkill, map[string][]byte, error) {
	e, err := s.entry(name)
	if err != nil {
		return updates.WebSkill{}, nil, err
	}
	res := Resolved{Site: s.url}
	if err := s.resolver.download(ctx, s.idx, e, &res); err != nil {
		return updates.WebSkill{}, nil, err
	}
	return updates.WebSkill{Digest: res.Digest, SourceURL: res.SourceURL}, res.files, nil
}
