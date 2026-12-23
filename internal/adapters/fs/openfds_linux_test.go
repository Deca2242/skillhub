package fs_test

import (
	"os"
	"slices"
	"strconv"
	"testing"
)

const fdDir = "/proc/self/fd"

func fdPath(fd int) string { return fdDir + "/" + strconv.Itoa(fd) }

func openFDs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(fdDir)
	mustNoErr(t, "readdir "+fdDir, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	return names
}
