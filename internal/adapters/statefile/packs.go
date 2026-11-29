package statefile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

const (
	packsFileName = "packs.json"
	packsVersion  = 1
)

// ErrUnsupportedPacksVersion reports a packs.json whose version is not 1.
var ErrUnsupportedPacksVersion = errors.New("unsupported packs version")

var _ ports.PackStore = (*Store)(nil)

type packsFile struct {
	Version int           `json:"version"`
	Packs   []domain.Pack `json:"packs"`
}

func (s *Store) packsFilePath() string {
	return filepath.Join(s.paths.StateDir(), packsFileName)
}

// LoadPacks reads all draft packs from Skillhub's versioned packs.json sidecar.
func (s *Store) LoadPacks() ([]domain.Pack, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pf, _, err := s.readPacksFile()
	if err != nil {
		return nil, err
	}
	if pf.Packs == nil {
		return []domain.Pack{}, nil
	}
	return pf.Packs, nil
}

// SavePacks atomically writes all draft packs to Skillhub's versioned packs.json sidecar.
func (s *Store) SavePacks(in []domain.Pack) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := s.packsFilePath()
	if err := s.paths.Check(path); err != nil {
		return fmt.Errorf("write packs: %w", err)
	}
	if err := validatePacks(in); err != nil {
		return err
	}
	if _, _, err := s.readPacksFile(); err != nil {
		return err
	}

	normalized := make([]domain.Pack, len(in))
	for i, p := range in {
		if p.Members == nil {
			p.Members = []string{}
		}
		normalized[i] = p
	}
	pf := packsFile{
		Version: packsVersion,
		Packs:   normalized,
	}
	data, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return fmt.Errorf("encode packs file: %w", err)
	}
	data = append(data, '\n')
	if _, err := decodePacksFile(data); err != nil {
		return fmt.Errorf("verify encoded packs: %w", err)
	}
	return writeFileAtomic(path, data, 0o644)
}

func (s *Store) readPacksFile() (packsFile, bool, error) {
	path := s.packsFilePath()
	if err := s.paths.Check(path); err != nil {
		return packsFile{}, false, fmt.Errorf("read packs: %w", err)
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return packsFile{Version: packsVersion, Packs: []domain.Pack{}}, false, nil
	}
	if err != nil {
		return packsFile{}, false, fmt.Errorf("read packs: %w", err)
	}
	pf, err := decodePacksFile(raw)
	if err != nil {
		return packsFile{}, false, err
	}
	return pf, true, nil
}

func decodePacksFile(raw []byte) (packsFile, error) {
	var pf packsFile
	if err := json.Unmarshal(raw, &pf); err != nil {
		return packsFile{}, fmt.Errorf("%w: %w", ports.ErrCorruptSidecar, err)
	}
	if pf.Version != packsVersion {
		return packsFile{}, fmt.Errorf("%w: %w: %d", ErrUnsupportedPacksVersion, ports.ErrUnsupportedSidecarVersion, pf.Version)
	}
	for i := range pf.Packs {
		if pf.Packs[i].Members == nil {
			pf.Packs[i].Members = []string{}
		}
	}
	if err := validatePacks(pf.Packs); err != nil {
		return packsFile{}, err
	}
	return pf, nil
}

func validatePacks(in []domain.Pack) error {
	seenPacks := make(map[string]struct{}, len(in))
	for _, p := range in {
		if p.Name == "" {
			return fmt.Errorf("%w: empty pack name", ports.ErrCorruptSidecar)
		}
		if _, dup := seenPacks[p.Name]; dup {
			return fmt.Errorf("%w: duplicate pack name %q", ports.ErrCorruptSidecar, p.Name)
		}
		seenPacks[p.Name] = struct{}{}

		seenMembers := make(map[string]struct{}, len(p.Members))
		for _, m := range p.Members {
			if m == "" {
				return fmt.Errorf("%w: empty member identity in pack %q", ports.ErrCorruptSidecar, p.Name)
			}
			if _, dup := seenMembers[m]; dup {
				return fmt.Errorf("%w: duplicate member %q in pack %q", ports.ErrCorruptSidecar, m, p.Name)
			}
			seenMembers[m] = struct{}{}
		}
	}
	return nil
}
