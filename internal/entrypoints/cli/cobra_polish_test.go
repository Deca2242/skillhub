package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/domain"

	"github.com/Deca2242/skillhub/internal/entrypoints/cli"
)

func TestS13HelpGroupsAndExamples(t *testing.T) {
	f := newFixture(t)

	t.Run("root help renders Spanish command groups and keeps Comandos", func(t *testing.T) {
		r := f.ok("--help")
		for _, want := range []string{
			"Inspección:",
			"Actualizaciones:",
			"Gestión:",
			"Configuración:",
			"Comandos:",
			"completion",
		} {
			if !strings.Contains(r.stdout, want) {
				t.Errorf("root --help lacks %q:\n%s", want, r.stdout)
			}
		}
		for _, english := range []string{"Usage:", "Flags:", "Available Commands", "Additional Commands", "help for", "[flags]"} {
			if strings.Contains(r.stdout, english) {
				t.Errorf("root --help contains English %q:\n%s", english, r.stdout)
			}
		}
		// Verify group ordering: Inspección < Actualizaciones < Gestión < Configuración < Comandos.
		order := []string{"Inspección:", "Actualizaciones:", "Gestión:", "Configuración:", "Comandos:"}
		last := -1
		for _, section := range order {
			idx := strings.Index(r.stdout, section)
			if idx <= last {
				t.Errorf("section %q out of order (idx=%d, last=%d):\n%s", section, idx, last, r.stdout)
			}
			last = idx
		}
	})

	t.Run("skills help renders Spanish subcommand groups", func(t *testing.T) {
		r := f.ok("skills", "--help")
		for _, want := range []string{"Inspección:", "Catálogo:", "Gestión:"} {
			if !strings.Contains(r.stdout, want) {
				t.Errorf("skills --help lacks %q:\n%s", want, r.stdout)
			}
		}
		for _, english := range []string{"Usage:", "Flags:", "Available Commands", "Additional Commands"} {
			if strings.Contains(r.stdout, english) {
				t.Errorf("skills --help contains English %q:\n%s", english, r.stdout)
			}
		}
	})

	t.Run("key commands include Ejemplos section", func(t *testing.T) {
		cmds := [][]string{
			{"skills", "install", "--help"},
			{"doctor", "fix", "--help"},
			{"undo", "--help"},
			{"settings", "set", "--help"},
			{"packs", "add", "--help"},
		}
		for _, args := range cmds {
			r := f.ok(args...)
			if !strings.Contains(r.stdout, "Ejemplos:") {
				t.Errorf("skillhub %v lacks Ejemplos section:\n%s", args, r.stdout)
			}
		}
	})
}

func TestS13ShellCompletionAndDynamicCompletors(t *testing.T) {
	t.Run("completion subcommand is enabled and writes script to stdout", func(t *testing.T) {
		f := newFixture(t)
		for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
			r := f.ok("completion", shell)
			if strings.TrimSpace(r.stdout) == "" {
				t.Errorf("completion %s produced empty output", shell)
			}
		}
		help := f.ok("completion", "--help").stdout
		for _, english := range []string{"Generate the autocompletion script", "Usage:", "Flags:", "Available Commands"} {
			if strings.Contains(help, english) {
				t.Errorf("completion --help contains English %q:\n%s", english, help)
			}
		}
	})

	t.Run("__complete settings set keys and values without network or state mutation", func(t *testing.T) {
		f := newFixture(t)
		r := f.ok("__complete", "settings", "set", "")
		for _, key := range []string{"check_interval", "notifications", "ignore"} {
			if !strings.Contains(r.stdout, key) {
				t.Errorf("__complete settings set lacks %q:\n%s", key, r.stdout)
			}
		}
		if !strings.Contains(r.stdout, ":4\n") {
			t.Errorf("__complete settings set expected ShellCompDirectiveNoFileComp (:4):\n%s", r.stdout)
		}

		filtered := f.ok("__complete", "settings", "set", "ch")
		if !strings.Contains(filtered.stdout, "check_interval") || strings.Contains(filtered.stdout, "notifications") {
			t.Errorf("__complete settings set ch unexpected:\n%s", filtered.stdout)
		}

		notif := f.ok("__complete", "settings", "set", "notifications", "")
		if !strings.Contains(notif.stdout, "true") || !strings.Contains(notif.stdout, "false") {
			t.Errorf("__complete settings set notifications values unexpected:\n%s", notif.stdout)
		}

		if _, err := os.Stat(f.home.Paths().StateFile()); !os.IsNotExist(err) {
			t.Errorf("__complete created state.json: %v", err)
		}
		if len(f.gh.Calls()) != 0 {
			t.Errorf("__complete hit GitHub: %+v", f.gh.Calls())
		}
	})

	t.Run("__complete --to and --from suggest known harnesses", func(t *testing.T) {
		m := newMachine(t)
		for _, args := range [][]string{
			{"__complete", "skills", "link", "archify", "--to", ""},
			{"__complete", "skills", "unlink", "archify", "--from", ""},
			{"__complete", "skills", "install", "acme/tools", "--to", ""},
			{"__complete", "doctor", "fix", "broken_link:.claude/skills/ghost", "--to", ""},
		} {
			r := m.ok(args...)
			if !strings.Contains(r.stdout, "claude-code") || !strings.Contains(r.stdout, ":4\n") {
				t.Errorf("skillhub %v = %q; want claude-code and :4", args, r.stdout)
			}
		}
		if len(m.gh.Calls()) != 0 {
			t.Errorf("__complete hit GitHub: %+v", m.gh.Calls())
		}
	})

	t.Run("__complete doctor fix --repair suggests repair kinds", func(t *testing.T) {
		m := newMachine(t)
		m.ghostLink()
		generic := m.ok("__complete", "doctor", "fix", "--repair", "")
		for _, kind := range []string{"delete_link", "reinstall", "adopt"} {
			if !strings.Contains(generic.stdout, kind) {
				t.Errorf("__complete doctor fix --repair lacks %q:\n%s", kind, generic.stdout)
			}
		}
		specific := m.ok("__complete", "doctor", "fix", "broken_link:.claude/skills/ghost", "--repair", "")
		if !strings.Contains(specific.stdout, "delete_link") || !strings.Contains(specific.stdout, ":4\n") {
			t.Errorf("__complete doctor fix specific --repair = %q", specific.stdout)
		}
	})

	t.Run("__complete packs and skills suggest local names without network or state writes", func(t *testing.T) {
		p := newPackMachine(t)
		p.home.WriteFile(".agents/skills/alpha/SKILL.md", "---\nname: alpha\ndescription: Alpha\n---\nbody\n")
		p.home.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
		p.ok("packs", "create", "seguridad")

		packNames := p.ok("__complete", "packs", "show", "")
		if !strings.Contains(packNames.stdout, "seguridad") || !strings.Contains(packNames.stdout, ":4\n") {
			t.Errorf("__complete packs show = %q", packNames.stdout)
		}
		packAddSkill := p.ok("__complete", "packs", "add", "seguridad", "")
		if !strings.Contains(packAddSkill.stdout, "alpha") || !strings.Contains(packAddSkill.stdout, ":4\n") {
			t.Errorf("__complete packs add second arg = %q", packAddSkill.stdout)
		}
		skillShow := p.ok("__complete", "skills", "show", "")
		if !strings.Contains(skillShow.stdout, "alpha") || !strings.Contains(skillShow.stdout, ":4\n") {
			t.Errorf("__complete skills show = %q", skillShow.stdout)
		}
		if len(p.gh.Calls()) != 0 {
			t.Errorf("__complete hit GitHub: %+v", p.gh.Calls())
		}
	})
}

func TestS13JSONOutputs(t *testing.T) {
	t.Run("doctor --json returns empty array when healthy and findings when present", func(t *testing.T) {
		f := newFixture(t)
		empty := f.ok("doctor", "--json")
		if strings.TrimSpace(empty.stdout) != "[]" {
			t.Errorf("doctor --json clean = %q, want []", empty.stdout)
		}

		m := newMachine(t)
		m.ghostLink()
		found := m.ok("doctor", "--json")
		var items []struct {
			ID        string   `json:"id"`
			Kind      string   `json:"kind"`
			Paths     []string `json:"paths"`
			Harnesses []string `json:"harnesses"`
		}
		if err := json.Unmarshal([]byte(found.stdout), &items); err != nil {
			t.Fatalf("doctor --json invalid JSON: %v\n%s", err, found.stdout)
		}
		var sawGhost bool
		for _, item := range items {
			if item.ID == "broken_link:.claude/skills/ghost" && item.Kind == "broken_link" {
				sawGhost = true
			}
		}
		if !sawGhost {
			t.Errorf("doctor --json did not include ghost link finding: %+v", items)
		}
	})

	t.Run("settings show --json returns stable snake_case JSON", func(t *testing.T) {
		f := newFixture(t)
		f.ok("settings", "set", "ignore", "alpha,beta")
		r := f.ok("settings", "show", "--json")
		var got struct {
			CheckInterval        string   `json:"check_interval"`
			CheckIntervalSeconds int64    `json:"check_interval_seconds"`
			Notifications        bool     `json:"notifications"`
			Ignore               []string `json:"ignore"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
			t.Fatalf("settings show --json invalid JSON: %v\n%s", err, r.stdout)
		}
		if got.CheckInterval != "1h" || got.CheckIntervalSeconds != 3600 || !got.Notifications ||
			len(got.Ignore) != 2 || got.Ignore[0] != "alpha" || got.Ignore[1] != "beta" {
			t.Errorf("settings show --json = %+v", got)
		}
	})

	t.Run("background status --json returns stable snake_case JSON", func(t *testing.T) {
		f := newFixture(t)
		before := f.ok("background", "status", "--json")
		var got struct {
			Installed bool `json:"installed"`
			Enabled   bool `json:"enabled"`
			Active    bool `json:"active"`
		}
		if err := json.Unmarshal([]byte(before.stdout), &got); err != nil {
			t.Fatalf("background status --json invalid JSON: %v\n%s", err, before.stdout)
		}
		if got.Installed || got.Enabled || got.Active {
			t.Errorf("background status --json before enable = %+v", got)
		}

		f.ok("background", "enable")
		after := f.ok("background", "status", "--json")
		if err := json.Unmarshal([]byte(after.stdout), &got); err != nil {
			t.Fatalf("background status --json after enable invalid JSON: %v\n%s", err, after.stdout)
		}
		if !got.Installed || !got.Enabled || !got.Active {
			t.Errorf("background status --json after enable = %+v", got)
		}
	})
}

func TestS13CobraValidatorsAndErrOrStderr(t *testing.T) {
	t.Run("required and coupled flags keep Spanish errors and allow --help", func(t *testing.T) {
		m := newMachine(t)
		r := m.run("", "skills", "unlink", "archify", "--dry-run")
		if r.code != 2 || !strings.Contains(r.stderr, "«skillhub skills unlink» necesita --from <harness>") {
			t.Errorf("unlink without --from = exit %d, stderr %q", r.code, r.stderr)
		}
		help := m.ok("skills", "link", "--help")
		if !strings.Contains(help.stdout, "Uso:") {
			t.Errorf("skills link --help failed:\n%s", help.stdout)
		}
		r = m.run("", "undo", "v2:disable", "--yes")
		if r.code != 2 || !strings.Contains(r.stderr, yesNeedsPlan) {
			t.Errorf("undo --yes without --plan = exit %d, stderr %q", r.code, r.stderr)
		}
		r = m.run("", "undo", "v2:disable", "--plan", "abc")
		if r.code != 2 || !strings.Contains(r.stderr, "--plan solo se usa junto con --yes") {
			t.Errorf("undo --plan without --yes = exit %d, stderr %q", r.code, r.stderr)
		}
		// --yes=false and --plan="" separately are neutral and must not fail as coupled flags.
		for _, args := range [][]string{
			{"skills", "install", "acme/tools", "--dry-run", "--yes=false"},
			{"skills", "install", "acme/tools", "--dry-run", "--plan="},
			{"undo", "archify", "--dry-run", "--yes=false"},
			{"undo", "archify", "--dry-run", "--plan="},
		} {
			r = m.run("", args...)
			if r.code == 2 && (strings.Contains(r.stderr, "yes") || strings.Contains(r.stderr, "plan")) {
				t.Errorf("%v failed on coupled yes/plan flags: exit %d, stderr %q", args, r.code, r.stderr)
			}
		}
		r = m.run("", "undo", "v2:disable", "--yes=true", "--plan=")
		if r.code != 2 || !strings.Contains(r.stderr, yesNeedsPlan) {
			t.Errorf("undo --yes=true --plan= = exit %d, stderr %q", r.code, r.stderr)
		}
		r = m.run("", "undo", "v2:disable", "--yes=false", "--plan=abc")
		if r.code != 2 || !strings.Contains(r.stderr, "--plan solo se usa junto con --yes") {
			t.Errorf("undo --yes=false --plan=abc = exit %d, stderr %q", r.code, r.stderr)
		}
	})

	t.Run("facade writes interrupted warning to cmd.ErrOrStderr instead of env.Stderr", func(t *testing.T) {
		f := newFixture(t)
		f.standard("alpha")
		f.record(domain.Operation{
			ID: "op-err-writer", Kind: domain.OperationApply, Target: "lock:alpha",
			RestoreSnapshotID: "snap-1", StartedAt: t0,
		})

		var envOut, envErr, cmdOut, cmdErr bytes.Buffer
		root := cli.NewRootForTest(cli.Env{
			Stdin:  strings.NewReader(""),
			Stdout: &envOut,
			Stderr: &envErr,
			NewApp: f.newApp,
		})
		root.SetOut(&cmdOut)
		root.SetErr(&cmdErr)
		root.SetArgs([]string{"scan"})
		if err := root.Execute(); err != nil {
			t.Fatalf("root.Execute() scan failed: %v", err)
		}
		if envErr.Len() != 0 {
			t.Errorf("facade wrote warning directly to env.Stderr: %q", envErr.String())
		}
		if !strings.Contains(cmdErr.String(), "aviso: hay una operación interrumpida") {
			t.Errorf("cmd.ErrOrStderr did not receive interrupted warning: %q", cmdErr.String())
		}
	})
}
