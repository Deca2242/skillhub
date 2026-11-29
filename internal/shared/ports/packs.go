package ports

import (
	"context"
	"errors"

	"github.com/Deca2242/skillhub/internal/shared/domain"
)

var (
	// ErrCorruptSidecar reports a persisted packs sidecar that violates identity invariants.
	ErrCorruptSidecar = errors.New("corrupt packs sidecar")
	// ErrUnsupportedSidecarVersion reports a packs sidecar with an unsupported version.
	ErrUnsupportedSidecarVersion = errors.New("unsupported packs version")
)

// PackStore persists draft packs under the shared state lock.
type PackStore interface {
	Lock(ctx context.Context) (func() error, error)
	LoadPacks() ([]domain.Pack, error)
	SavePacks(packs []domain.Pack) error
}
