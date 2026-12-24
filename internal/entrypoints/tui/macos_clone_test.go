package tui_test

import (
	iofs "io/fs"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// noACLs is the file port of macOS: it cannot read ACLs.
type noACLs struct{ *fsadapter.FileOps }

func (noACLs) EntryMetadata(path string) (uint64, bool, bool, error) {
	return 0, false, false, &iofs.PathError{Op: "metadata", Path: path, Err: ports.ErrACLsUnreadable}
}

func TestTUIRemoveOfACloneOnMacOSSaysItIsAMacOSLimit(t *testing.T) {
	for _, refuse := range []bool{true, false} {
		mc := newMachine(t)
		mc.deps = func(d *app.Deps) {
			d.RefuseCloneWrites = refuse
			d.Files = noACLs{d.Files.(*fsadapter.FileOps)}
		}
		m := openSized(t, mc.newApp(), 120, 40)
		selectSkill(t, m, "karpathy-guidelines")
		before := mc.hash()
		pressRun(m, "e")
		if m.InPlanForTest() || mc.hash() != before {
			t.Fatalf("refuse=%v: e opened a plan or wrote something", refuse)
		}
		for _, w := range []string{"n macOS skillhub no puede eliminar una skill que es un clon de git", "(ACL)", "no se cambió nada", "a mano"} {
			if !strings.Contains(m.StatusForTest(), w) {
				t.Errorf("refuse=%v: status lacks %q: %q", refuse, w, m.StatusForTest())
			}
		}
	}
}
