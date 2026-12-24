package testsupport

import (
	"os"
	"testing"
)

// realMacAllowed is the second lock of the realmac tag: a GitHub Actions job
// that also asked for the real tools. A tag given by mistake on a personal Mac
// keeps the shims and skips the tests.
func realMacAllowed() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("SKILLHUB_REALMAC") == "1"
}

// RequireRealMac skips a test that drives the real launchctl or osascript
// unless both variables of the second lock are set.
func RequireRealMac(tb testing.TB) {
	tb.Helper()
	if !realMacAllowed() {
		tb.Skip("needs GITHUB_ACTIONS=true and SKILLHUB_REALMAC=1: only for the disposable macOS runner")
	}
}
