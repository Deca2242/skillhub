// Package version reports the release and VCS metadata of the binary.
package version

import (
	"runtime/debug"
	"strings"
)

// These defaults can be replaced by the linker with -ldflags -X.
var (
	Version = "dev"
	Commit  = ""
	Date    = ""
)

// String returns the version and any available commit and date.
func String() string {
	info, _ := debug.ReadBuildInfo()
	return format(Version, Commit, Date, info)
}

func format(version, commit, date string, info *debug.BuildInfo) string {
	if info != nil {
		if version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if commit == "" {
					commit = setting.Value[:min(len(setting.Value), 7)]
				}
			case "vcs.time":
				if date == "" {
					date = setting.Value
				}
			}
		}
	}
	var details []string
	if commit != "" {
		details = append(details, commit)
	}
	if date != "" {
		details = append(details, date)
	}
	if len(details) == 0 {
		return version
	}
	return version + " (" + strings.Join(details, ", ") + ")"
}
