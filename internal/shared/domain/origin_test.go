package domain_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestGitHubRemoteOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, remote, repo, catalog string
		github                      bool
	}{
		{"HTTPS remote", " https://GitHub.COM/Owner/Repo.git/ ", "Owner/Repo", "owner/repo", true},
		{"SSH remote", "ssh://git@github.com:22/Owner/Repo.git", "Owner/Repo", "owner/repo", true},
		{"Git remote", "git://github.com/Owner/Repo", "Owner/Repo", "owner/repo", true},
		{"SCP remote", "git@github.com:Owner/Repo.git", "Owner/Repo", "owner/repo", true},
		{"GitHub host without a repository", "https://github.com", "", "", true},
		{"GitHub path with detail", "https://github.com/Owner/Repo/tree/main", "Owner/Repo/tree/main", "owner/repo", true},
		{"Catalog shorthand", "Owner/Repo.git/", "", "owner/repo", false},
		{"Catalog URL without a scheme", "WWW.GitHub.com/Owner/Repo", "", "owner/repo", false},
		{"Catalog GitHub alias", "https://www.github.com/Owner/Repo", "", "owner/repo", false},
		{"Other provider", "git@www.example.org:Owner/Repo.git", "", "example.org/owner/repo", false},
		{"Other host mentioning GitHub", "ssh://github.com@example.org:22/Owner/Repo", "", "example.org/owner/repo", false},
		{"Local path with a colon", "/dir/github.com:repo", "", "/dir/github.com:repo", false},
		{"Empty origin", " ", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, github := domain.GitHubRemoteRepo(tc.remote)
			if repo != tc.repo || github != tc.github {
				t.Errorf("GitHubRemoteRepo(%q) = (%q, %t), want (%q, %t)", tc.remote, repo, github, tc.repo, tc.github)
			}
			if got := domain.NormalizeCatalogOrigin(tc.remote); got != tc.catalog {
				t.Errorf("NormalizeCatalogOrigin(%q) = %q, want %q", tc.remote, got, tc.catalog)
			}
		})
	}
}
