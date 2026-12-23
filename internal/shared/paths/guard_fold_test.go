package paths

import "testing"

func TestWithinFoldsCaseOnlyWhenAsked(t *testing.T) {
	for _, tt := range []struct {
		path, prefix string
		fold, want   bool
	}{
		{"/Users/ana/.agents", "/Users/ana", false, true},
		{"/users/ANA/.agents", "/Users/ana", false, false},
		{"/users/ANA/.agents", "/Users/ana", true, true},
		{"/USERS/ANA", "/Users/ana", true, true},
		{"/users/anabel", "/Users/ana", true, false},
		{"/users", "/Users/ana", true, false},
	} {
		if got := within(tt.path, tt.prefix, tt.fold); got != tt.want {
			t.Errorf("within(%q, %q, %t) = %t, want %t", tt.path, tt.prefix, tt.fold, got, tt.want)
		}
	}
}
