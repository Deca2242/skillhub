package foldname_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

func TestIsGit(t *testing.T) {
	for name, want := range map[string]bool{
		".git": true, ".GIT": true, ".Git": true, ".g\u200cit": true, ".git\ufeff": true,
		".github": false, "git": false, ".gitignore": false, "": false,
	} {
		if got := foldname.IsGit(name); got != want {
			t.Errorf("IsGit(%q) = %v, want %v", name, got, want)
		}
	}
}
