package statefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// AINoticeFileName is the file, in the state directory, that remembers the
// addresses for which the user accepted the first-time notice of the AI
// summary (docs/design-v3.md section 8). It lives in skillhub's own state,
// never in a project (R4).
const AINoticeFileName = "ai-notice.json"

const aiNoticeVersion = 1

var (
	errAINoticeCorrupt = errors.New("ai-notice.json is corrupt")
	errAINoticeVersion = errors.New("ai-notice.json has an unknown version")
)

// aiNoticeFile is ai-notice.json: when the notice was accepted, by address.
type aiNoticeFile struct {
	Version  int               `json:"version"`
	Accepted map[string]string `json:"accepted"`
}

func (s *Store) aiNoticePath() string { return s.paths.AINoticeFile() }

// AINoticeAccepted reports whether the user accepted the notice for baseURL.
// A file that cannot be read is not an acceptance, and the error says why.
func (s *Store) AINoticeAccepted(baseURL string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.readAINotice()
	if err != nil {
		return false, err
	}
	_, ok := f.Accepted[baseURL]
	return ok, nil
}

// AcceptAINotice records that the user accepted the notice for baseURL, at
// at. The caller holds the state lock. It refuses to replace a file it cannot
// read.
func (s *Store) AcceptAINotice(baseURL string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.readAINotice()
	if err != nil {
		return err
	}
	f.Accepted[baseURL] = at.UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the AI notice: %w", err)
	}
	path := s.aiNoticePath()
	if err := s.paths.Check(path); err != nil {
		return fmt.Errorf("write the AI notice: %w", err)
	}
	return writeFileAtomic(path, append(data, '\n'), 0o644)
}

func (s *Store) readAINotice() (aiNoticeFile, error) {
	path := s.aiNoticePath()
	if err := s.paths.Check(path); err != nil {
		return aiNoticeFile{}, fmt.Errorf("read the AI notice: %w", err)
	}
	empty := aiNoticeFile{Version: aiNoticeVersion, Accepted: map[string]string{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return aiNoticeFile{}, fmt.Errorf("read the AI notice: %w", err)
	}
	var f aiNoticeFile
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&f); err != nil {
		return aiNoticeFile{}, fmt.Errorf("%w: %s: %v", errAINoticeCorrupt, path, err)
	}
	if f.Version != aiNoticeVersion {
		return aiNoticeFile{}, fmt.Errorf("%w: %s has version %d", errAINoticeVersion, path, f.Version)
	}
	if f.Accepted == nil {
		f.Accepted = map[string]string{}
	}
	return f, nil
}
