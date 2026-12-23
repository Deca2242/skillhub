package risk

import "testing"

// A comparison scans both versions with the names of both, so naming a file
// only the other version has does not read as a use of the network.
func TestScanWithKnownRecognizesFilesOfTheOtherVersion(t *testing.T) {
	files := []File{{Path: "SKILL.md", Mode: "100644", Data: []byte("Read setup.sh first.\n")}}
	has := func(p Profile) bool {
		for _, it := range p.Items {
			if it.Capability == CapNetwork {
				return true
			}
		}
		return false
	}
	if !has(Scan(files)) {
		t.Fatal("the name alone reads as a domain; the test needs that")
	}
	if has(ScanWithKnown(files, []string{"scripts/setup.sh"})) {
		t.Error("a known file name reads as a domain")
	}
}
