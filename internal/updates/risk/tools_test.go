package risk_test

import (
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/updates/risk"
)

func TestScanToolsAllowedToolsFormats(t *testing.T) {
	tests := []struct {
		name           string
		path           string
		data           string
		wantTargets    []string
		wantLines      map[string]int
		absentTargets  []string
		wantUnanalyzed []string
	}{
		{
			name: "space separated string keeps Bash specifier whole",
			path: "SKILL.md",
			data: "---\nname: demo\nallowed-tools: Read Edit Bash(git *) Bash(npm run test)\n---\nbody\n",
			wantTargets: []string{
				"Bash(git *)",
				"Bash(npm run test)",
				"Edit",
				"Read",
			},
			wantLines: map[string]int{
				"Read":               3,
				"Edit":               3,
				"Bash(git *)":        3,
				"Bash(npm run test)": 3,
			},
		},
		{
			name: "comma separated string with specifiers",
			path: "SKILL.md",
			data: "---\nname: demo\nallowed-tools: Read, Grep, Glob, Bash(git diff *), Bash(go:*)\n---\nbody\n",
			wantTargets: []string{
				"Bash(git diff *)",
				"Bash(go:*)",
				"Glob",
				"Grep",
				"Read",
			},
			wantLines: map[string]int{
				"Read":             3,
				"Bash(git diff *)": 3,
				"Bash(go:*)":       3,
			},
		},
		{
			name: "mixed delimiters and comma or space inside parentheses",
			path: "SKILL.md",
			data: "---\nname: demo\nallowed-tools: Read, Write Bash(git log, status) Bash(\"echo a, b\")\n---\nbody\n",
			wantTargets: []string{
				`Bash("echo a, b")`,
				"Bash(git log, status)",
				"Read",
				"Write",
			},
		},
		{
			name: "yaml block list",
			path: "SKILL.md",
			data: "---\nname: demo\nallowed-tools:\n  - Read\n  - Bash(git *)\n  - mcp__context7__query-docs\n---\nbody\n",
			wantTargets: []string{
				"Bash(git *)",
				"Read",
				"mcp__context7__query-docs",
			},
			wantLines: map[string]int{
				"Read":                      4,
				"Bash(git *)":               5,
				"mcp__context7__query-docs": 6,
			},
		},
		{
			name: "yaml flow list",
			path: "SKILL.md",
			data: "---\nname: demo\nallowed-tools: [Read, \"Bash(git *)\", Grep]\n---\nbody\n",
			wantTargets: []string{
				"Bash(git *)",
				"Grep",
				"Read",
			},
			wantLines: map[string]int{
				"Read":        3,
				"Bash(git *)": 3,
				"Grep":        3,
			},
		},
		{
			name: "utf8 bom and crlf frontmatter",
			path: "SKILL.md",
			data: "\xEF\xBB\xBF---\r\nname: demo\r\nallowed-tools: Read, Bash(go:*)\r\n---\r\nbody\r\n",
			wantTargets: []string{
				"Bash(go:*)",
				"Read",
			},
			wantLines: map[string]int{
				"Read":       3,
				"Bash(go:*)": 3,
			},
		},
		{
			name: "triple dash inside block scalar does not close frontmatter",
			path: "SKILL.md",
			data: "---\ndescription: |\n  ---not-close\nallowed-tools: Read\n---\nbody\n",
			wantTargets: []string{
				"Read",
			},
			wantLines: map[string]int{
				"Read": 4,
			},
		},
		{
			name:        "hooks map present in frontmatter",
			path:        "SKILL.md",
			data:        "---\nname: demo\nhooks:\n  PreToolUse:\n    - matcher: Bash\n      hooks:\n        - type: command\n          command: ./check.sh\n---\nbody\n",
			wantTargets: []string{"hooks"},
			wantLines:   map[string]int{"hooks": 3},
		},
		{
			name:          "empty or null hooks do not emit hooks tool",
			path:          "SKILL.md",
			data:          "---\nname: demo\nhooks: {}\n---\nbody\n",
			absentTargets: []string{"hooks"},
		},
		{
			name:          "null hooks key does not emit hooks tool",
			path:          "SKILL.md",
			data:          "---\nname: demo\nhooks:\n---\nbody\n",
			absentTargets: []string{"hooks"},
		},
		{
			name:        "both allowed-tools and hooks emitted together",
			path:        "SKILL.md",
			data:        "---\nallowed-tools: Read\nhooks:\n  Stop:\n    - hooks:\n        - type: command\n          command: echo done\n---\n",
			wantTargets: []string{"Read", "hooks"},
			wantLines:   map[string]int{"Read": 2, "hooks": 3},
		},
		{
			name:          "no frontmatter is valid and has no tools",
			path:          "SKILL.md",
			data:          "# Plain skill\nNo header here.\n",
			absentTargets: []string{"Read", "hooks"},
		},
		{
			name:          "empty frontmatter is valid and has no tools",
			path:          "SKILL.md",
			data:          "---\n---\nbody\n",
			absentTargets: []string{"Read", "hooks"},
		},
		{
			name:          "double cr before lf does not open frontmatter",
			path:          "SKILL.md",
			data:          "---\r\r\nallowed-tools: Read\r\n---\r\n",
			absentTargets: []string{"Read"},
		},
		{
			name:          "non SKILL.md file frontmatter is ignored for tools",
			path:          "README.md",
			data:          "---\nallowed-tools: Read\nhooks:\n  PreToolUse: []\n---\n",
			absentTargets: []string{"Read", "hooks"},
		},
		{
			name:           "unclosed frontmatter goes to unanalyzed",
			path:           "SKILL.md",
			data:           "---\nname: demo\nallowed-tools: Read\n",
			wantUnanalyzed: []string{"SKILL.md"},
		},
		{
			name:           "invalid yaml syntax goes to unanalyzed",
			path:           "SKILL.md",
			data:           "---\nallowed-tools: [Read\n---\nbody\n",
			wantUnanalyzed: []string{"SKILL.md"},
		},
		{
			name:           "non mapping yaml root goes to unanalyzed",
			path:           "SKILL.md",
			data:           "---\n- Read\n- Write\n---\nbody\n",
			wantUnanalyzed: []string{"SKILL.md"},
		},
		{
			name:           "allowed-tools map value goes to unanalyzed",
			path:           "SKILL.md",
			data:           "---\nallowed-tools:\n  foo: bar\n---\nbody\n",
			wantUnanalyzed: []string{"SKILL.md"},
		},
		{
			name:           "allowed-tools boolean scalar goes to unanalyzed",
			path:           "SKILL.md",
			data:           "---\nallowed-tools: true\n---\nbody\n",
			wantUnanalyzed: []string{"SKILL.md"},
		},
		{
			name:           "allowed-tools list with non scalar element goes to unanalyzed",
			path:           "SKILL.md",
			data:           "---\nallowed-tools:\n  - Read\n  - nested: bad\n---\nbody\n",
			wantUnanalyzed: []string{"SKILL.md"},
		},
		{
			name:           "duplicate frontmatter keys go to unanalyzed",
			path:           "SKILL.md",
			data:           "---\nallowed-tools: Read\nallowed-tools: Write\n---\nbody\n",
			wantUnanalyzed: []string{"SKILL.md"},
		},
		{
			name: "empty allowed-tools string and list are valid with no tools",
			path: "SKILL.md",
			data: "---\nallowed-tools: \"\"\n---\nbody\n",
		},
		{
			name: "empty allowed-tools list is valid with no tools",
			path: "SKILL.md",
			data: "---\nallowed-tools: []\n---\nbody\n",
		},
		{
			name: "unclosed parenthesis keeps trailing token whole",
			path: "SKILL.md",
			data: "---\nallowed-tools: Read Bash(git *\n---\nbody\n",
			wantTargets: []string{
				"Bash(git *",
				"Read",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := risk.Scan([]risk.File{{
				Path: tt.path,
				Mode: "100644",
				Data: []byte(tt.data),
			}})

			if !slices.Equal(p.Unanalyzed, tt.wantUnanalyzed) {
				t.Fatalf("Unanalyzed = %v, want %v", p.Unanalyzed, tt.wantUnanalyzed)
			}

			var gotTargets []string
			for _, it := range p.Items {
				if it.Capability == risk.CapTools {
					gotTargets = append(gotTargets, it.Target)
					if it.Mention {
						t.Errorf("tool %q Mention = true, want false", it.Target)
					}
					if wantLine, ok := tt.wantLines[it.Target]; ok {
						wantEv := risk.Evidence{Path: tt.path, Line: wantLine}
						if !slices.Contains(it.Evidence, wantEv) {
							t.Errorf("tool %q Evidence = %+v, want containing %+v", it.Target, it.Evidence, wantEv)
						}
					}
				}
			}
			slices.Sort(gotTargets)
			wantSorted := slices.Clone(tt.wantTargets)
			slices.Sort(wantSorted)
			if !slices.Equal(gotTargets, wantSorted) {
				t.Fatalf("tool targets = %v, want %v (all items: %+v)", gotTargets, wantSorted, p.Items)
			}

			for _, absent := range tt.absentTargets {
				assertNoItem(t, p, risk.CapTools, absent)
			}
		})
	}
}
