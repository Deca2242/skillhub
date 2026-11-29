package skillslock_test

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

var benchLockSink domain.SkillsLock

// benchFileOps is a minimal in-memory ports.FileOps that avoids recording call
// histories across benchmark iterations so allocation measurements stay clean.
type benchFileOps struct {
	ports.FileOps
	path string
	data []byte
	perm fs.FileMode
}

func (f *benchFileOps) ReadFile(path string) ([]byte, error) {
	if path != f.path {
		return nil, &fs.PathError{Op: "read", Path: path, Err: fs.ErrNotExist}
	}
	return f.data, nil
}

func (f *benchFileOps) Mode(path string) (fs.FileMode, error) {
	if path != f.path {
		return 0, &fs.PathError{Op: "stat", Path: path, Err: fs.ErrNotExist}
	}
	return f.perm, nil
}

func (f *benchFileOps) WriteFileAtomic(path string, data []byte, perm fs.FileMode) error {
	f.path = path
	f.data = data
	f.perm = perm
	return nil
}

func syntheticLockJSON(n int) []byte {
	var b strings.Builder
	b.WriteString("{\n  \"version\": 3,\n  \"skills\": {")
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		name := fmt.Sprintf("skill-%03d", i)
		fmt.Fprintf(&b, "\n    %q: {\n"+
			"      \"source\": \"acme/repo-%02d\",\n"+
			"      \"sourceType\": \"github\",\n"+
			"      \"sourceUrl\": \"https://github.com/acme/repo-%02d.git\",\n"+
			"      \"skillPath\": \"skills/%s/SKILL.md\",\n"+
			"      \"skillFolderHash\": \"%040x\",\n"+
			"      \"commit\": \"%040x\",\n"+
			"      \"installedAt\": \"2026-11-01T00:00:00.000Z\",\n"+
			"      \"updatedAt\": \"2026-11-20T00:00:00.000Z\"\n"+
			"    }", name, i%10, i%10, name, i+1, i+1000)
	}
	b.WriteString("\n  },\n  \"dismissed\": {},\n  \"lastSelectedAgents\": [\"claude-code\", \"codex\"]\n}\n")
	return []byte(b.String())
}

func BenchmarkReadAndUpdateEntry(b *testing.B) {
	p := testsupport.NewHome(b).Paths()

	b.Run("read_50", func(b *testing.B) {
		files := &benchFileOps{path: p.SkillsLockFile(), data: syntheticLockJSON(50), perm: 0o644}
		store := skillslock.New(p, files)

		b.ReportAllocs()
		for b.Loop() {
			lock, err := store.Read()
			if err != nil {
				b.Fatal(err)
			}
			benchLockSink = lock
		}
	})

	b.Run("read_200", func(b *testing.B) {
		files := &benchFileOps{path: p.SkillsLockFile(), data: syntheticLockJSON(200), perm: 0o644}
		store := skillslock.New(p, files)

		b.ReportAllocs()
		for b.Loop() {
			lock, err := store.Read()
			if err != nil {
				b.Fatal(err)
			}
			benchLockSink = lock
		}
	})

	b.Run("update_50", func(b *testing.B) {
		files := &benchFileOps{path: p.SkillsLockFile(), data: syntheticLockJSON(50), perm: 0o644}
		store := skillslock.New(p, files)
		update := ports.LockEntryUpdate{
			FolderHash: "abcdef0123456789abcdef0123456789abcdef01",
			Commit:     "1234567890abcdef1234567890abcdef12345678",
			UpdatedAt:  time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC),
		}

		b.ReportAllocs()
		for b.Loop() {
			if err := store.UpdateEntry("skill-025", update); err != nil {
				b.Fatal(err)
			}
		}
	})
}
