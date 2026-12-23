package insight

import (
	"strings"
	"testing"
)

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		name  string
		runes int
		want  int
	}{
		{name: "zero", runes: 0, want: 0},
		{name: "negative", runes: -40, want: 0},
		{name: "one rune rounds up to one token", runes: 1, want: 1},
		{name: "exact multiple of four", runes: 4, want: 1},
		{name: "five runes rounds up to two", runes: 5, want: 2},
		{name: "two digits exact", runes: 40, want: 10},
		{name: "largest two-digit value", runes: 396, want: 99},
		{name: "crosses into three digits", runes: 397, want: 100},
		{name: "three digits rounds down", runes: 416, want: 100},
		{name: "three digits rounds half up", runes: 420, want: 110},
		{name: "three digits ceil before sig fig rounding", runes: 1017, want: 260},
		{name: "carries from 995 to 1000", runes: 3980, want: 1000},
		{name: "carries from 994 rounds to 990", runes: 3976, want: 990},
		{name: "four digits rounds down", runes: 4996, want: 1200},
		{name: "four digits rounds half up", runes: 5000, want: 1300},
		{name: "example from design", runes: 26000, want: 6500},
		{name: "carries from 9995 to 10000", runes: 39980, want: 10000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EstimateTokens(tt.runes); got != tt.want {
				t.Errorf("EstimateTokens(%d) = %d, want %d", tt.runes, got, tt.want)
			}
		})
	}
}

func TestRuleFor(t *testing.T) {
	defaultWant := LoadRule{
		Name:                   true,
		Description:            true,
		Path:                   false,
		MaxDescriptionRunes:    0,
		OmitDescriptionWhenOff: false,
		Confirmed:              false,
	}

	tests := []struct {
		name    string
		harness string
		want    LoadRule
	}{
		{
			name:    "claude-code",
			harness: "claude-code",
			want: LoadRule{
				Name:                   true,
				Description:            true,
				Path:                   false,
				MaxDescriptionRunes:    1536,
				OmitDescriptionWhenOff: true,
				Confirmed:              true,
			},
		},
		{
			name:    "codex omits description by default",
			harness: "codex",
			want: LoadRule{
				Name:                   true,
				Description:            false,
				Path:                   true,
				MaxDescriptionRunes:    0,
				OmitDescriptionWhenOff: false,
				Confirmed:              true,
			},
		},
		{
			name:    "gemini-cli",
			harness: "gemini-cli",
			want: LoadRule{
				Name:                   true,
				Description:            true,
				Path:                   false,
				MaxDescriptionRunes:    0,
				OmitDescriptionWhenOff: false,
				Confirmed:              true,
			},
		},
		{
			name:    "known harness without own rule uses unconfirmed default",
			harness: "opencode",
			want:    defaultWant,
		},
		{
			name:    "pi without own rule uses unconfirmed default",
			harness: "pi",
			want:    defaultWant,
		},
		{
			name:    "cursor without own rule uses unconfirmed default",
			harness: "cursor",
			want:    defaultWant,
		},
		{
			name:    "unknown harness uses unconfirmed default",
			harness: "unknown-harness",
			want:    defaultWant,
		},
		{
			name:    "empty harness uses unconfirmed default",
			harness: "",
			want:    defaultWant,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RuleFor(tt.harness); got != tt.want {
				t.Errorf("RuleFor(%q) = %+v, want %+v", tt.harness, got, tt.want)
			}
		})
	}
}

func TestAlwaysRunes(t *testing.T) {
	tests := []struct {
		name          string
		harness       string
		skillName     string
		description   string
		path          string
		invocationOff bool
		want          int
	}{
		{
			name:        "claude-code counts name and description ignoring path",
			harness:     "claude-code",
			skillName:   "go-testing",
			description: "Write Go tests.",
			path:        "/home/user/.claude/skills/go-testing/SKILL.md",
			want:        len("go-testing") + len("Write Go tests."),
		},
		{
			name:        "claude-code applies 1536-rune description cap",
			harness:     "claude-code",
			skillName:   "big",
			description: strings.Repeat("a", 2000),
			want:        3 + 1536,
		},
		{
			name:        "claude-code exact 1536-rune description is not reduced",
			harness:     "claude-code",
			skillName:   "exact",
			description: strings.Repeat("a", 1536),
			want:        5 + 1536,
		},
		{
			name:          "claude-code drops description when invocation is off",
			harness:       "claude-code",
			skillName:     "deploy",
			description:   "Deploy safely to production.",
			path:          "/home/user/.claude/skills/deploy/SKILL.md",
			invocationOff: true,
			want:          len("deploy"),
		},
		{
			name:        "codex counts name and path ignoring description",
			harness:     "codex",
			skillName:   "go-testing",
			description: "Ignored description text.",
			path:        "/home/user/.agents/skills/go-testing/SKILL.md",
			want:        len("go-testing") + len("/home/user/.agents/skills/go-testing/SKILL.md"),
		},
		{
			name:          "codex ignores invocationOff for always-loaded fields",
			harness:       "codex",
			skillName:     "deploy",
			description:   "Ignored description text.",
			path:          "/home/user/.agents/skills/deploy/SKILL.md",
			invocationOff: true,
			want:          len("deploy") + len("/home/user/.agents/skills/deploy/SKILL.md"),
		},
		{
			name:        "gemini-cli counts name and description ignoring path",
			harness:     "gemini-cli",
			skillName:   "go-testing",
			description: "Write Go tests.",
			path:        "/home/user/.gemini/skills/go-testing/SKILL.md",
			want:        len("go-testing") + len("Write Go tests."),
		},
		{
			name:        "gemini-cli has no per-skill description cap",
			harness:     "gemini-cli",
			skillName:   "big",
			description: strings.Repeat("x", 2000),
			want:        3 + 2000,
		},
		{
			name:          "gemini-cli keeps description when invocation is off",
			harness:       "gemini-cli",
			skillName:     "deploy",
			description:   "Deploy safely to production.",
			invocationOff: true,
			want:          len("deploy") + len("Deploy safely to production."),
		},
		{
			name:        "default rule counts name and description ignoring path",
			harness:     "opencode",
			skillName:   "notes",
			description: "Organize notes.",
			path:        "/home/user/.config/opencode/skills/notes/SKILL.md",
			want:        len("notes") + len("Organize notes."),
		},
		{
			name:          "default rule keeps description when invocation is off",
			harness:       "opencode",
			skillName:     "notes",
			description:   "Organize notes.",
			invocationOff: true,
			want:          len("notes") + len("Organize notes."),
		},
		{
			name:        "accents and emoji count runes not bytes",
			harness:     "gemini-cli",
			skillName:   "café🚀",
			description: "Revisión rápida 🧪✨",
			want:        5 + 18,
		},
		{
			name:        "claude-code caps multibyte descriptions by rune count",
			harness:     "claude-code",
			skillName:   "ñ",
			description: strings.Repeat("é", 1536),
			want:        1 + 1536,
		},
		{
			name:        "claude-code truncates multibyte descriptions above rune cap",
			harness:     "claude-code",
			skillName:   "🚀",
			description: strings.Repeat("é", 1600),
			want:        1 + 1536,
		},
		{
			name:      "codex counts multibyte path by runes not bytes",
			harness:   "codex",
			skillName: "guía",
			path:      "/home/josé/skills/guía/SKILL.md",
			want:      4 + 31,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rule := RuleFor(tt.harness)
			if got := AlwaysRunes(rule, tt.skillName, tt.description, tt.path, tt.invocationOff); got != tt.want {
				t.Errorf("AlwaysRunes(%q) = %d, want %d", tt.harness, got, tt.want)
			}
		})
	}
}
