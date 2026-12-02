package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The draft packs of the previous idea were retired (P0.6): `packs` is not a
// command any more and must answer exactly like any other unknown command.
func TestPacksCommandIsRetiredAndBehavesLikeAnyUnknownCommand(t *testing.T) {
	f := newFixture(t)

	ref := f.run(nil, "nonexistent")
	if ref.code == 0 {
		t.Fatalf("reference unknown command exited 0: %+v", ref)
	}
	if !strings.Contains(ref.stderr, "comando desconocido «nonexistent»") {
		t.Fatalf("reference unknown command message = %q", ref.stderr)
	}

	for _, args := range [][]string{{"packs"}, {"packs", "list"}, {"packs", "create", "x"}} {
		got := f.run(nil, args...)
		want := strings.ReplaceAll(ref.stderr, "nonexistent", args[0])
		if got.code != ref.code {
			t.Errorf("skillhub %v exit = %d, want %d", args, got.code, ref.code)
		}
		if got.stderr != want {
			t.Errorf("skillhub %v stderr = %q, want %q", args, got.stderr, want)
		}
		if got.stdout != ref.stdout {
			t.Errorf("skillhub %v stdout = %q, want %q", args, got.stdout, ref.stdout)
		}
	}
}

// `skills show --json` keeps every other field and no longer carries packs,
// even when a legacy packs.json is on disk; the app neither reads nor deletes it.
func TestSkillsShowJSONKeepsItsFieldsWithoutPacksAndLeavesLegacyFileAlone(t *testing.T) {
	f := newFixture(t)
	f.home.WriteFile(".agents/skills/alpha/SKILL.md", "---\nname: alpha\ndescription: Alpha skill\n---\nbody\n")
	f.home.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
	f.home.WriteFile(".agents/.skill-lock.json", `{"version":3,"skills":{"alpha":{"source":"acme/skills","sourceType":"github","skillPath":"skills/alpha/SKILL.md","skillFolderHash":"1111"}}}`+"\n")

	keys := func(raw string) []string {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("invalid json: %v\n%s", err, raw)
		}
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}

	before := f.ok("skills", "show", "alpha", "--json").stdout
	// summary, summary_source and themes are the fields of the skills by theme
	// (technologies is omitted: nothing in alpha names one).
	want := []string{"activity", "description", "id", "issues", "locations", "name", "origin", "sightings", "skillhub_state", "state", "summary", "summary_source", "themes"}
	if got := keys(before); !slices.Equal(got, want) {
		t.Fatalf("skills show --json keys = %v, want %v\n%s", got, want, before)
	}

	legacy := filepath.Join(f.home.Paths().StateDir(), "packs.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"version":1,"packs":[{"name":"seguridad","members":[{"id":"lock:alpha"}]}]}`)
	if err := os.WriteFile(legacy, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	after := f.ok("skills", "show", "alpha", "--json").stdout
	if after != before {
		t.Errorf("skills show --json changed with a legacy packs.json:\nbefore: %s\nafter:  %s", before, after)
	}
	text := f.ok("skills", "show", "alpha").stdout
	if strings.Contains(text, "Packs (borradores)") {
		t.Errorf("skills show mentions packs:\n%s", text)
	}
	if got, err := os.ReadFile(legacy); err != nil || !bytes.Equal(got, raw) {
		t.Errorf("legacy packs.json was touched: err=%v content=%q", err, got)
	}
}
