package domain

import "strings"

// GitHubRemoteRepo extracts the case-preserving repository path from a remote
// pointing at github.com. The boolean identifies the host, not the validity
// of the repository path: inventory can recognize a remote that updates
// cannot use.
func GitHubRemoteRepo(remote string) (repo string, github bool) {
	host, path, ok := splitRemote(strings.TrimSpace(remote))
	if !ok || !strings.EqualFold(host, "github.com") {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git"), true
}

// NormalizeCatalogOrigin returns a lowercase comparison key for a catalog
// origin. It accepts shorthand as well as remotes, and for GitHub retains only
// owner/repo so repository links compare equal to catalog entries.
func NormalizeCatalogOrigin(raw string) string {
	origin := strings.TrimSpace(raw)
	if host, path, ok := splitRemote(origin); ok {
		return catalogHostAndPath(host, path)
	}
	host, path, slash := strings.Cut(origin, "/")
	if slash && (strings.EqualFold(host, "github.com") || strings.EqualFold(host, "www.github.com")) {
		return catalogHostAndPath(host, path)
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(origin, "/"), ".git"))
}

// splitRemote handles URL and scp syntax. It separates host from user/port
// without normalizing the host or repository path for any particular caller.
func splitRemote(remote string) (host, path string, ok bool) {
	if _, rest, url := strings.Cut(remote, "://"); url {
		host, path, _ = strings.Cut(rest, "/")
		host = host[strings.LastIndex(host, "@")+1:]
		host, _, _ = strings.Cut(host, ":")
		return host, path, true
	}
	host, path, ok = strings.Cut(remote, ":")
	if !ok || strings.Contains(host, "/") {
		return "", "", false
	}
	return host[strings.LastIndex(host, "@")+1:], path, true
}

func catalogHostAndPath(host, path string) string {
	host = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "github.com" {
		owner, rest, ok := strings.Cut(path, "/")
		if ok {
			repo, _, _ := strings.Cut(rest, "/")
			path = owner + "/" + repo
		}
		return strings.ToLower(path)
	}
	if path == "" {
		return host
	}
	return host + "/" + strings.ToLower(path)
}
