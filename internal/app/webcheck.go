package app

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// WebCheckProblem returns the kind of the error the update check reported for
// a website skill, ErrSiteUnavailable or one of the website install kinds, so
// the entrypoints can word it; nil for an error it does not recognize.
func WebCheckProblem(err error) error {
	if err == nil {
		return nil
	}
	for _, r := range webRefusals {
		for _, c := range r.causes {
			if errors.Is(err, c) {
				return r.kind
			}
		}
	}
	// A failed request carries its reason code (the curl adapter).
	var fetch interface{ CatalogReason() string }
	if errors.As(err, &fetch) {
		return ErrSiteUnavailable
	}
	return nil
}

// WebSkills returns the website host of every skill the lock records as
// installed from a website, by skill id. A website publishes no commits, so
// the entrypoints name it where they would name one.
func (a *App) WebSkills() (map[string]string, error) {
	lock, err := a.d.Lock.Read()
	if err != nil {
		return nil, fmt.Errorf("read the skills lock: %w", err)
	}
	out := map[string]string{}
	for _, e := range lock.Entries {
		if e.SourceType != "well-known" {
			continue
		}
		host := e.Source
		if u, err := url.Parse(e.SourceBaseURL); err == nil && u.Host != "" {
			host = strings.TrimPrefix(u.Host, "www.")
		}
		out[domain.LockID(e.Name)] = host
	}
	return out, nil
}
