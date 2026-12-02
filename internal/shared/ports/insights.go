package ports

import (
	"errors"

	"github.com/Deca2242/skillhub/internal/shared/domain"
)

var (
	// ErrInsightsCorrupt reports an insights.json that is not valid JSON.
	ErrInsightsCorrupt = errors.New("insights.json is corrupt")
	// ErrInsightsVersion reports an insights.json of an unknown version.
	ErrInsightsVersion = errors.New("insights.json has an unknown version")
)

// InsightStore keeps the user's corrections in insights.json. The caller holds
// the state lock around a read-modify-write.
type InsightStore interface {
	// LoadInsights reads the file; a missing one is empty. It returns an error
	// matching ErrInsightsCorrupt or ErrInsightsVersion for a bad one.
	LoadInsights() (domain.InsightsFile, error)
	// SaveInsights writes the file atomically; it refuses to replace a corrupt
	// or unknown-version one with the same errors.
	SaveInsights(domain.InsightsFile) error
}
