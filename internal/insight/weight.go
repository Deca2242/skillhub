package insight

import "unicode/utf8"

// LoadRule describes which metadata fields an agent always loads into context
// for a visible skill before activation.
type LoadRule struct {
	Name                   bool
	Description            bool
	Path                   bool
	MaxDescriptionRunes    int  // 0 means no per-skill description cap is documented.
	OmitDescriptionWhenOff bool // true when disable-model-invocation omits the description.
	Confirmed              bool
}

// General fallback rule when an agent has no documented rule of its own.
// Source: https://agentskills.io/specification (checked 2026-12-21).
// Progressive disclosure loads name and description; the spec caps description
// length at 1024 characters for validation without prescribing runtime
// truncation, so MaxDescriptionRunes stays 0 and Confirmed is false.
var defaultLoadRule = LoadRule{
	Name:        true,
	Description: true,
	Confirmed:   false,
}

// Per-harness rules keyed by the ids in internal/data/agents.json.
var loadRules = map[string]LoadRule{
	// Source: https://code.claude.com/docs/en/skills (checked 2026-12-21).
	// Lists name and description; combined description and when_to_use text is
	// truncated at 1536 characters, and disable-model-invocation: true omits
	// the description from context (manual slash-command invocation only).
	"claude-code": {
		Name:                   true,
		Description:            true,
		MaxDescriptionRunes:    1536,
		OmitDescriptionWhenOff: true,
		Confirmed:              true,
	},
	// Source: https://developers.openai.com/codex/skills (checked 2026-12-21).
	// Starting in Codex CLI 0.176.0, omit_skill_descriptions defaults to true
	// so only name and path (location) are included initially; earlier releases
	// (<= 0.175.0) included descriptions, and features.omit_skill_descriptions
	// = false in ~/.codex/config.toml restores them.
	"codex": {
		Name:        true,
		Description: false,
		Path:        true,
		Confirmed:   true,
	},
	// Source: https://geminicli.com/docs/cli/skills/ (checked 2026-12-21).
	// Injects only name and description into the system prompt at session start;
	// no per-skill description truncation cap is documented.
	"gemini-cli": {
		Name:        true,
		Description: true,
		Confirmed:   true,
	},
}

// RuleFor returns the always-loaded context rule for harness, falling back to
// the unconfirmed general rule for agents without their own documented entry.
func RuleFor(harness string) LoadRule {
	if r, ok := loadRules[harness]; ok {
		return r
	}
	return defaultLoadRule
}

// AlwaysRunes counts the Unicode runes always loaded into context for a skill
// under rule. It counts runes rather than UTF-8 bytes and applies rule's
// description cap when set.
func AlwaysRunes(rule LoadRule, name, description, path string, invocationOff bool) int {
	total := 0
	if rule.Name {
		total += utf8.RuneCountInString(name)
	}
	if rule.Description && !(invocationOff && rule.OmitDescriptionWhenOff) {
		n := utf8.RuneCountInString(description)
		if rule.MaxDescriptionRunes > 0 && n > rule.MaxDescriptionRunes {
			n = rule.MaxDescriptionRunes
		}
		total += n
	}
	if rule.Path {
		total += utf8.RuneCountInString(path)
	}
	return total
}

// EstimateTokens estimates tokens as ceil(runes/4) rounded to two significant
// figures (half away from zero). Zero or negative input returns 0.
func EstimateTokens(runes int) int {
	if runes <= 0 {
		return 0
	}
	raw := runes / 4
	if runes%4 != 0 {
		raw++
	}
	if raw < 100 {
		return raw
	}
	unit := 10
	for raw/unit >= 100 {
		unit *= 10
	}
	q, r := raw/unit, raw%unit
	if r*2 >= unit {
		q++
	}
	return q * unit
}
