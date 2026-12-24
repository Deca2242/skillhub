//go:build darwin && realmac

package testsupport

// The realmac build tag runs the contract tests of the macOS adapters against
// the real launchctl and osascript, on a disposable GitHub runner only. HOME
// and the XDG variables are still fake. Without the second lock the shims stay.
func init() {
	if realMacAllowed() {
		realTools["launchctl"] = true
		realTools["osascript"] = true
	}
}
