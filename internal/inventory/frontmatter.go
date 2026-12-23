package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	iofs "io/fs"
	"path/filepath"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// gentleAuthor marks gentle-ai's copies in their frontmatter
// (local-inventory.md section 8, A18).
const gentleAuthor = "gentleman-programming"

// frontmatter is what the inventory reads from a SKILL.md header.
type frontmatter struct {
	name        string
	description string
	author      string
	// headings are the "#" and "##" titles of the SKILL.md body.
	headings []string
	// runes is the Unicode rune count of the full SKILL.md file.
	runes int
	// modelInvocationOff is true only when disable-model-invocation is boolean true.
	modelInvocationOff bool
}

// frontmatter reads the SKILL.md of the folder dir once. A file without a
// header, or with one that does not parse, has an empty header; its titles
// are read either way.
func (s *scan) frontmatter(dir string) (frontmatter, error) {
	if s.frontmatters == nil {
		s.frontmatters = map[string]frontmatter{}
	}
	if fm, ok := s.frontmatters[dir]; ok {
		return fm, nil
	}
	data, err := s.deps.Files.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil && !errors.Is(err, iofs.ErrNotExist) {
		return frontmatter{}, &unreadError{path: dir, err: fmt.Errorf("read the SKILL.md: %w", err)}
	}
	fm := parseFrontmatter(data)
	fm.headings = insight.Headings(string(data))
	fm.runes = utf8.RuneCount(data)
	s.frontmatters[dir] = fm
	return fm, nil
}

func parseFrontmatter(data []byte) frontmatter {
	var rest []byte
	switch {
	case bytes.HasPrefix(data, []byte("---\n")):
		rest = data[4:]
	case bytes.HasPrefix(data, []byte("---\r\n")):
		rest = data[5:]
	default:
		return frontmatter{}
	}
	idx := bytes.Index(rest, []byte("\n---"))
	if idx < 0 {
		return frontmatter{}
	}
	header := rest[:idx]
	if len(header) > 0 && header[len(header)-1] == '\r' {
		header = header[:len(header)-1]
	}
	if bytes.Contains(header, []byte("\r\n")) {
		header = bytes.ReplaceAll(header, []byte("\r\n"), []byte("\n"))
	}
	var fields map[string]any
	if err := yaml.Unmarshal(header, &fields); err != nil {
		return frontmatter{}
	}
	var fm frontmatter
	fm.name, _ = fields["name"].(string)
	fm.description, _ = fields["description"].(string)
	fm.modelInvocationOff, _ = fields["disable-model-invocation"].(bool)
	if metadata, ok := fields["metadata"].(map[string]any); ok {
		fm.author, _ = metadata["author"].(string)
	}
	return fm
}

// gentleManagesSkills reports whether gentle-ai's state lists its skills
// component. Without that, a gentle-ai author in a frontmatter hides nothing.
// A state file that does not parse counts as not listing it, so nothing is
// hidden by mistake.
func gentleManagesSkills(files ports.FileOps, stateFile string) (bool, error) {
	data, err := files.ReadFile(stateFile)
	if errors.Is(err, iofs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read gentle-ai's state: %w", err)
	}
	var state struct {
		Components []json.RawMessage `json:"components"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return false, nil
	}
	for _, raw := range state.Components {
		var name string
		if json.Unmarshal(raw, &name) == nil && name == "skills" {
			return true, nil
		}
	}
	return false, nil
}
