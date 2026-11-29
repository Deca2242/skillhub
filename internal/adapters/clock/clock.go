// Package clock is the wall-clock adapter.
package clock

import (
	"time"

	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// System reads the wall clock.
type System struct{}

var _ ports.Clock = System{}

// Now returns the current time.
func (System) Now() time.Time { return time.Now() }
