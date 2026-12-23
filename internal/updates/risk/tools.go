package risk

import (
	"bytes"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Tool capability extraction parses SKILL.md YAML frontmatter using the
// repository's existing yaml/v3 dependency (internal/inventory's parser is
// unexported and silently ignores parse errors, and internal/updates cannot be
// imported from this subpackage).
//
// Format references:
//   - https://code.claude.com/docs/en/skills (allowed-tools accepts space- or
//     comma-separated strings or YAML lists with specifiers like "Bash(git *)";
//     hooks declares skill lifecycle hooks in frontmatter)
//   - https://agentskills.io/specification (allowed-tools is an optional,
//     experimental space-separated string of pre-approved tools)

const maxYAMLAliasDepth = 16

type parsedTool struct {
	target string
	line   int
}

func scanTools(b *profileBuilder, cleanPath string, data []byte) {
	if cleanPath != "SKILL.md" {
		return
	}
	tools, ok := parseSkillTools(data)
	if !ok {
		b.addUnanalyzed(cleanPath)
		return
	}
	for _, tool := range tools {
		b.add(CapTools, truncateUTF8(tool.target, maxTargetLen), false, Evidence{
			Path: cleanPath,
			Line: tool.line,
		}, "")
	}
}

// parseSkillTools reads allowed-tools and hooks from SKILL.md YAML
// frontmatter. ok is false when a header is present but unreadable or uses an
// unexpected schema for allowed-tools, so callers never treat it as "no tools".
func parseSkillTools(data []byte) ([]parsedTool, bool) {
	header, hasHeader, ok := extractFrontmatter(data)
	if !ok {
		return nil, false
	}
	if !hasHeader || len(bytes.TrimSpace(header)) == 0 {
		return nil, true
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(header, &doc); err != nil {
		return nil, false
	}
	if len(doc.Content) == 0 {
		return nil, true
	}
	root := derefYAMLAlias(doc.Content[0], 0)
	if root == nil {
		return nil, false
	}
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		return nil, true
	}
	if root.Kind != yaml.MappingNode || len(root.Content)%2 != 0 {
		return nil, false
	}

	seen := make(map[string]struct{}, len(root.Content)/2)
	var out []parsedTool
	for i := 0; i < len(root.Content); i += 2 {
		keyNode := derefYAMLAlias(root.Content[i], 0)
		valNode := derefYAMLAlias(root.Content[i+1], 0)
		if keyNode == nil || valNode == nil {
			return nil, false
		}
		if keyNode.Kind == yaml.ScalarNode {
			if _, dup := seen[keyNode.Value]; dup {
				return nil, false
			}
			seen[keyNode.Value] = struct{}{}
		}
		if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
			continue
		}
		switch keyNode.Value {
		case "allowed-tools":
			parsed, ok := parseAllowedToolsNode(valNode)
			if !ok {
				return nil, false
			}
			out = append(out, parsed...)
		case "hooks":
			if hasHooksValue(valNode) {
				// Line 1 of SKILL.md is the opening "---" fence.
				out = append(out, parsedTool{target: "hooks", line: keyNode.Line + 1})
			}
		}
	}
	return out, true
}

func extractFrontmatter(data []byte) (header []byte, hasHeader, ok bool) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	var rest []byte
	switch {
	case bytes.HasPrefix(data, []byte("---\n")):
		rest = data[4:]
	case bytes.HasPrefix(data, []byte("---\r\n")):
		rest = data[5:]
	default:
		return nil, false, true
	}

	offset := 0
	for offset < len(rest) {
		end := bytes.IndexByte(rest[offset:], '\n')
		var line []byte
		next := len(rest)
		if end >= 0 {
			line = rest[offset : offset+end]
			next = offset + end + 1
		} else {
			line = rest[offset:]
		}
		if string(bytes.TrimRight(line, " \t\r")) == "---" {
			hdr := rest[:offset]
			if bytes.Contains(hdr, []byte("\r\n")) {
				hdr = bytes.ReplaceAll(hdr, []byte("\r\n"), []byte("\n"))
			}
			return hdr, true, true
		}
		offset = next
	}
	return nil, true, false
}

func derefYAMLAlias(n *yaml.Node, depth int) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		if depth >= maxYAMLAliasDepth || n.Alias == nil {
			return nil
		}
		n = n.Alias
		depth++
	}
	return n
}

func parseAllowedToolsNode(val *yaml.Node) ([]parsedTool, bool) {
	switch val.Kind {
	case yaml.ScalarNode:
		if val.Tag == "!!null" {
			return nil, true
		}
		if val.Tag != "!!str" {
			return nil, false
		}
		specs := splitToolSpecifiers(val.Value)
		out := make([]parsedTool, 0, len(specs))
		for _, spec := range specs {
			out = append(out, parsedTool{target: spec, line: val.Line + 1})
		}
		return out, true
	case yaml.SequenceNode:
		out := make([]parsedTool, 0, len(val.Content))
		for _, elem := range val.Content {
			elem = derefYAMLAlias(elem, 0)
			if elem == nil || elem.Kind != yaml.ScalarNode {
				return nil, false
			}
			if elem.Tag == "!!null" {
				continue
			}
			if elem.Tag != "!!str" {
				return nil, false
			}
			if spec := strings.TrimSpace(elem.Value); spec != "" {
				out = append(out, parsedTool{target: spec, line: elem.Line + 1})
			}
		}
		return out, true
	default:
		return nil, false
	}
}

func hasHooksValue(val *yaml.Node) bool {
	switch val.Kind {
	case yaml.ScalarNode:
		if val.Tag == "!!null" {
			return false
		}
		return val.Tag != "!!str" || strings.TrimSpace(val.Value) != ""
	case yaml.MappingNode, yaml.SequenceNode:
		return len(val.Content) > 0
	default:
		return true
	}
}

// splitToolSpecifiers splits an allowed-tools string on spaces and commas
// while preserving parenthesized specifiers such as "Bash(git *)" or
// "Bash(git log, status)" and quoted arguments whole.
func splitToolSpecifiers(raw string) []string {
	var (
		out     []string
		start   int
		depth   int
		quote   byte
		escaped bool
	)
	flush := func(end int) {
		if tok := strings.TrimSpace(raw[start:end]); tok != "" {
			out = append(out, tok)
		}
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			if c == '\\' && quote == '"' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r', ',':
			if depth == 0 {
				flush(i)
				start = i + 1
			}
		}
	}
	flush(len(raw))
	return out
}
