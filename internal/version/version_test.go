package version

import (
	"runtime/debug"
	"testing"

	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

func TestFormatVersion(t *testing.T) {
	const date = "2026-11-28T00:00:00Z"
	info := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "0123456789abcdef"},
			{Key: "vcs.time", Value: date},
		},
	}
	tests := []struct {
		name                  string
		version, commit, date string
		info                  *debug.BuildInfo
		want                  string
	}{
		{name: "no metadata", version: "dev", want: "dev"},
		{name: "development module", version: "dev", info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, want: "dev"},
		{name: "tagged module without VCS", version: "dev", info: &debug.BuildInfo{Main: info.Main}, want: "v1.2.3"},
		{name: "build info fills missing fields", version: "dev", info: info, want: "v1.2.3 (0123456, " + date + ")"},
		{name: "linker values win", version: "2.0.0", commit: "abcdef0", date: "2026-10-01", info: info, want: "2.0.0 (abcdef0, 2026-10-01)"},
		{name: "partial linker values", version: "2.0.0", commit: "abcdef0", info: info, want: "2.0.0 (abcdef0, " + date + ")"},
		{name: "commit only", version: "dev", commit: "0123456", want: "dev (0123456)"},
		{name: "date only", version: "dev", date: date, want: "dev (" + date + ")"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := format(tt.version, tt.commit, tt.date, tt.info); got != tt.want {
				t.Errorf("format() = %q, want %q", got, tt.want)
			}
		})
	}
}
