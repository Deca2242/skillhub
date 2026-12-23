package text

import "strings"

// CapTag identifies the behavioral change tag of a capability review line.
type CapTag int

const (
	CapTagNone CapTag = iota
	CapTagAppeared
	CapTagKept
	CapTagChanged
	CapTagDisappeared
	CapTagUnread
	CapTagBrings
)

// TUI strings for behavioral capability reviews (S1e).
var (
	TUICapabilitiesLoading  = "Analizando capacidades..."
	TUICapabilitiesWait     = "Las capacidades todavía se están analizando; espera un momento antes de confirmar."
	TUICapabilitiesAllTitle = "Qué cambia en cada skill:"
	TUIScrollConfirmFooter  = "esc no • ↑/↓ desplazar"
)

// CapabilityLineTag reports the leading tag token of a capability line
// formatted by this package, returning CapTagNone for titles, continuations,
// mentions, and notices.
func CapabilityLineTag(line string) CapTag {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return CapTagNone
	}
	first := fields[0]
	// Multi-word tags (for example "SIN LEER") match on their first two words.
	if len(fields) >= 2 && first+" "+fields[1] == capTagUnread {
		return CapTagUnread
	}
	switch first {
	case capTagAppeared:
		return CapTagAppeared
	case capTagKept:
		return CapTagKept
	case capTagChanged:
		return CapTagChanged
	case capTagDisappeared:
		return CapTagDisappeared
	case capTagUnread:
		return CapTagUnread
	case capTagBrings:
		return CapTagBrings
	default:
		return CapTagNone
	}
}
