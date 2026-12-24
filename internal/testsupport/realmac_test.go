package testsupport_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/testsupport"
)

// The tests against the real macOS tools run only on a GitHub runner that
// asked for them: either variable alone is not enough.
func TestRequireRealMacNeedsBothVariables(t *testing.T) {
	for _, tt := range []struct {
		name, actions, opt string
		skipped            bool
	}{
		{"neither", "", "", true},
		{"only actions", "true", "", true},
		{"only opt-in", "", "1", true},
		{"other values", "1", "true", true},
		{"both", "true", "1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GITHUB_ACTIONS", tt.actions)
			t.Setenv("SKILLHUB_REALMAC", tt.opt)
			var skipped bool
			t.Run("probe", func(t *testing.T) {
				defer func() { skipped = t.Skipped() }()
				testsupport.RequireRealMac(t)
			})
			if skipped != tt.skipped {
				t.Errorf("skipped = %v, want %v", skipped, tt.skipped)
			}
		})
	}
}
