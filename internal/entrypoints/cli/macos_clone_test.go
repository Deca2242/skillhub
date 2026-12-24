package cli_test

import (
	iofs "io/fs"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// noACLs is the file port of macOS: it cannot read ACLs.
type noACLs struct{ *fsadapter.FileOps }

func (noACLs) EntryMetadata(path string) (uint64, bool, bool, error) {
	return 0, false, false, &iofs.PathError{Op: "metadata", Path: path, Err: ports.ErrACLsUnreadable}
}

// macOS composes both: clones are read only, and the file port refuses them.
func likeMacOS(d *app.Deps) {
	d.RefuseCloneWrites = true
	d.Files = noACLs{d.Files.(*fsadapter.FileOps)}
}

func TestRemovingACloneOnMacOSSaysItIsAMacOSLimit(t *testing.T) {
	want := []string{"en macOS skillhub no puede eliminar una skill que es un clon de git",
		"(ACL)", "no se cambió nada", "a mano", "la carpeta del clon"}
	// The app refuses up front; without that, the file port's refusal stops
	// the plan. Both must read the same.
	target := "git:" + graphtest.KarpathySkill
	for name, compose := range map[string]func(*app.Deps){
		"app": likeMacOS,
		"file port": func(d *app.Deps) {
			likeMacOS(d)
			d.RefuseCloneWrites = false
		},
	} {
		m := newMachine(t)
		m.deps = compose
		r := m.run("", "skills", "remove", target, "--allow-provider", "--dry-run")
		if r.code != 2 {
			t.Errorf("%s: exit %d\n%s%s", name, r.code, r.stdout, r.stderr)
		}
		for _, w := range want {
			if !strings.Contains(r.stderr, w) {
				t.Errorf("%s: stderr lacks %q: %s", name, w, r.stderr)
			}
		}
		if !m.exists(graphtest.KarpathySkill + "/SKILL.md") {
			t.Errorf("%s: the clone changed", name)
		}
	}
}

// Where Linux would refuse the removal too, macOS says what it always said.
func TestOtherRefusalsOnMacOSKeepTheirWords(t *testing.T) {
	const want = "skillhub: en macOS todavía no se hacen cambios en clones de git (aplicar, desactivar, eliminar, activar ni deshacer); no se cambió nada. Revisarlos y verlos sí funciona\n"
	for name, setup := range map[string]func(*testing.T, *fixture) string{
		"the user's own clone": addReadableClone,
		"a folder inside a repository": func(_ *testing.T, f *fixture) string {
			f.standard("alpha")
			f.home.WriteFile(".agents/.git/HEAD", "ref: refs/heads/main\n")
			return "alpha"
		},
	} {
		f := newFixture(t)
		target := setup(t, f)
		f.deps = likeMacOS
		r := f.run(nil, "skills", "remove", target, "--dry-run")
		if r.code != 2 || r.stderr != want {
			t.Errorf("%s: exit %d, stderr %q", name, r.code, r.stderr)
		}
	}
}
