package domain_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestSkillExcludesSizeAndModelInvocationFromJSON(t *testing.T) {
	base := domain.Skill{
		ID:          domain.LockID("example"),
		Name:        "example",
		Aliases:     []string{},
		Description: "Guía rápida",
		Origin: domain.Origin{
			Kind: domain.OriginLock,
			Lock: &domain.LockOrigin{
				Source:     "owner/repo",
				SkillPath:  "skills/example/SKILL.md",
				FolderHash: "abc123",
			},
		},
		Locations: []domain.Location{
			{
				Path:           "/home/user/.agents/skills/example",
				AgentID:        domain.StoreAgentID,
				Kind:           domain.LocationReal,
				ContentTreeSHA: "def456",
			},
		},
		State:  domain.StateUnchecked,
		Issues: []domain.Issue{},
	}

	populated := base
	populated.Headings = []string{"Overview", "Usage"}
	populated.SkillMDRunes = 4321
	populated.ModelInvocationOff = true

	wantJSON, err := json.Marshal(base)
	if err != nil {
		t.Fatalf("Marshal base: %v", err)
	}
	gotJSON, err := json.Marshal(populated)
	if err != nil {
		t.Fatalf("Marshal populated: %v", err)
	}
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("JSON changed when SkillMDRunes and ModelInvocationOff were set:\n got: %s\nwant: %s", gotJSON, wantJSON)
	}

	const exactWant = `{"id":"lock:example","name":"example","aliases":[],"description":"Guía rápida","origin":{"kind":"lock","lock":{"source":"owner/repo","skill_path":"skills/example/SKILL.md","folder_hash":"abc123"}},"locations":[{"path":"/home/user/.agents/skills/example","agent_id":"store","kind":"real","content_tree_sha":"def456"}],"state":"unchecked","issues":[]}`
	if string(gotJSON) != exactWant {
		t.Fatalf("JSON bytes differ from expected contract:\n got: %s\nwant: %s", gotJSON, exactWant)
	}
}
