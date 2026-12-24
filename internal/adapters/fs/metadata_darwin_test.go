package fs_test

import (
	"errors"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestEntryMetadataRefusesWithTheACLSentinel(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile("file", "x")
	_, _, _, err := fsadapter.NewFileOps(h.Paths().Guard()).EntryMetadata(h.Path("file"))
	if !errors.Is(err, ports.ErrACLsUnreadable) {
		t.Errorf("EntryMetadata = %v, want ErrACLsUnreadable", err)
	}
}
