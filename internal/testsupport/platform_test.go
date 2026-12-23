package testsupport_test

import (
	"os"
	"testing"

	"github.com/Deca2242/skillhub/internal/testsupport"
)

// The probe answers for the volume it is given and leaves nothing behind.
func TestFoldsCaseMatchesTheVolumeAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	got := testsupport.FoldsCase(t, dir)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("probe left %v, %v", entries, err)
	}
	if err := os.Mkdir(dir+"/a", 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := os.Lstat(dir + "/A")
	if want := err == nil; got != want {
		t.Errorf("FoldsCase = %v, want %v", got, want)
	}
}
