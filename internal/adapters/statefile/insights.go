package statefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var _ ports.InsightStore = (*Store)(nil)

// LoadInsights reads insights.json. A missing file is an empty one.
func (s *Store) LoadInsights() (domain.InsightsFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readInsights()
}

// SaveInsights writes insights.json atomically. The caller holds the state
// lock around a read-modify-write. It refuses to replace a file that is
// corrupt or of an unknown version, so data of a newer version is never lost.
func (s *Store) SaveInsights(f domain.InsightsFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := s.paths.InsightsFile()
	if err := s.paths.Check(path); err != nil {
		return fmt.Errorf("write insights: %w", err)
	}
	if _, err := s.readInsights(); err != nil {
		return err
	}
	f.Version = domain.InsightsFileVersion
	if f.Items == nil {
		f.Items = map[string]domain.InsightEntry{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encode insights: %w", err)
	}
	return writeFileAtomic(path, append(data, '\n'), 0o644)
}

func (s *Store) readInsights() (domain.InsightsFile, error) {
	path := s.paths.InsightsFile()
	if err := s.paths.Check(path); err != nil {
		return domain.InsightsFile{}, fmt.Errorf("read insights: %w", err)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return domain.InsightsFile{Version: domain.InsightsFileVersion, Items: map[string]domain.InsightEntry{}}, nil
	}
	if err != nil {
		return domain.InsightsFile{}, fmt.Errorf("read insights: %w", err)
	}
	var f domain.InsightsFile
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&f); err != nil {
		return domain.InsightsFile{}, fmt.Errorf("%w: %s: %v", ports.ErrInsightsCorrupt, path, err)
	}
	if f.Version != domain.InsightsFileVersion {
		return domain.InsightsFile{}, fmt.Errorf("%w: %s has version %d", ports.ErrInsightsVersion, path, f.Version)
	}
	if f.Items == nil {
		f.Items = map[string]domain.InsightEntry{}
	}
	return f, nil
}
