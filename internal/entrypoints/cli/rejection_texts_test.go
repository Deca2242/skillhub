package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// publishReserved publishes acme/shared with one skill of a reserved key.
func (m *machine) publishReserved() {
	m.t.Helper()
	m.gh.AddRepo("acme/shared", "main")
	writeTree(m.t, filepath.Join(m.upstream, "skills", "x"), map[string]string{
		"SKILL.md": "---\nname: _shared\ndescription: notes\n---\nbody\n",
	})
	m.gh.Commit(m.t, "acme/shared", "main", m.upstream)
}

func TestInstallingAReservedKeySaysWhy(t *testing.T) {
	for _, tt := range []struct {
		lang, want string
	}{
		{"es", "skillhub no puede gestionar una skill con esa clave: su carpeta o su enlace quedaría en una zona reservada; no se instaló nada"},
		{"en", "skillhub cannot manage a skill with that key: its folder or its link would be in a reserved zone; nothing was installed"},
	} {
		t.Run(tt.lang, func(t *testing.T) {
			if tt.lang == "en" {
				useEnglish(t)
			}
			m := newMachine(t)
			m.publishReserved()
			before := m.hash()

			r := m.run("", "skills", "install", "acme/shared", "--dry-run")

			if r.code != 2 || !strings.Contains(r.stderr, tt.want) {
				t.Errorf("exit %d, stderr %q; want 2 and %q", r.code, r.stderr, tt.want)
			}
			if m.hash() != before {
				t.Error("a refusal wrote something")
			}
		})
	}
}

// breakAgentsLink moves ~/.agents away and leaves a link to nowhere there.
func (m *machine) breakAgentsLink() {
	m.t.Helper()
	agents := filepath.Dir(m.p.StoreDir())
	must(m.t, os.Rename(agents, agents+".away"))
	must(m.t, os.Symlink(agents+".gone", agents))
}

func TestRecoverOverABrokenAgentsLinkSaysWhatToCheck(t *testing.T) {
	for _, tt := range []struct {
		lang, want string
	}{
		{"es", "~/.agents, o una de sus carpetas (skills o .skillhub), es un enlace que no lleva a una carpeta. Revisa a dónde apunta y corrígelo. Si quedó una operación sin terminar, recupérala después."},
		{"en", "~/.agents, or one of its folders (skills or .skillhub), is a link that does not lead to a folder. Check where it points and fix it. If an operation was left unfinished, recover it afterwards."},
	} {
		t.Run(tt.lang, func(t *testing.T) {
			if tt.lang == "en" {
				useEnglish(t)
			}
			m := newMachine(t)
			m.pendingV2()
			m.breakAgentsLink()
			before := m.hash()

			r := m.run("", "recover")

			if r.code != 2 || !strings.Contains(r.stderr, tt.want) {
				t.Errorf("exit %d, stderr %q; want 2 and %q", r.code, r.stderr, tt.want)
			}
			if m.hash() != before {
				t.Error("a refusal wrote something")
			}
		})
	}
}

func TestRecoverOfADamagedRecordSaysWhatToCheck(t *testing.T) {
	for _, tt := range []struct {
		lang, want string
	}{
		{"es", "el registro de la operación interrumpida está dañado: su id de snapshot «../..» no es válido. No se recuperó la operación. Revisa state.json en la carpeta de estado de skillhub."},
		{"en", "the record of the interrupted operation is damaged: its snapshot id “../..” is not valid. The operation was not recovered. Check state.json in the skillhub state folder."},
	} {
		t.Run(tt.lang, func(t *testing.T) {
			if tt.lang == "en" {
				useEnglish(t)
			}
			m := newMachine(t)
			must(t, statefile.New(m.p).RecordOperation(domain.Operation{
				ID: "op-1", Kind: domain.OperationApply, Target: "lock:archify", CandidateID: "c",
				RestoreSnapshotID: "../..", StartedAt: m.clock.Now(),
			}))
			// recover takes the state lock, which creates its file.
			m.run("", "recover")
			before := m.hash()

			r := m.run("", "recover")

			if r.code != 2 || !strings.Contains(r.stderr, tt.want) {
				t.Errorf("exit %d, stderr %q; want 2 and %q", r.code, r.stderr, tt.want)
			}
			if m.hash() != before {
				t.Error("a refusal wrote something")
			}
		})
	}
}

func TestDisableAndLinkOfOutsideSymlinkSayWhy(t *testing.T) {
	for _, tt := range []struct {
		lang, want, notFound string
	}{
		{
			"es",
			"la carpeta de «ext» es un enlace hacia otro lugar; skillhub no la gestiona y no se cambió nada",
			"no hay ninguna skill administrable «nope»",
		},
		{
			"en",
			"the folder of “ext” is a link to another place; skillhub does not manage it and nothing was changed",
			"there is no manageable skill “nope”",
		},
	} {
		t.Run(tt.lang, func(t *testing.T) {
			if tt.lang == "en" {
				useEnglish(t)
			}
			m := newMachine(t)
			m.h.WriteFile("projects/elsewhere/SKILL.md", "---\nname: ext\ndescription: external\n---\nbody\n")
			m.h.Symlink(".agents/skills/ext", "../../projects/elsewhere")
			before := m.hash()

			for _, args := range [][]string{
				{"skills", "disable", "ext", "--dry-run"},
				{"skills", "link", "ext", "--to", "junie", "--dry-run"},
			} {
				r := m.run("", args...)
				if r.code != 2 || !strings.Contains(r.stderr, tt.want) {
					t.Errorf("%v: exit %d, stderr %q; want 2 and %q", args, r.code, r.stderr, tt.want)
				}
			}

			r := m.run("", "skills", "disable", "nope", "--dry-run")
			if r.code != 2 || !strings.Contains(r.stderr, tt.notFound) {
				t.Errorf("disable nope: exit %d, stderr %q; want 2 and %q", r.code, r.stderr, tt.notFound)
			}
			if m.hash() != before {
				t.Error("a refusal wrote something")
			}
		})
	}
}

func TestSettingsSetAIKeyEnvNeverRepeatsValue(t *testing.T) {
	const secret = "sk-pasted-secret-98765"
	for _, tt := range []struct {
		lang, wantKey, wantModel string
	}{
		{"es", "valor no válido para ai_key_env: ai_key_env no es un nombre de variable válido", "valor no válido para ai_model: «bad\\nvalue»"},
		{"en", "invalid value for ai_key_env: ai_key_env is not a valid variable name", "invalid value for ai_model: “bad\\nvalue”"},
	} {
		t.Run(tt.lang, func(t *testing.T) {
			if tt.lang == "en" {
				useEnglish(t)
			}
			f := newFixture(t)
			withAI(t, f)

			r := f.run(nil, "settings", "set", "ai_key_env", secret)
			if r.code != 2 || strings.Contains(r.stderr, secret) || !strings.Contains(r.stderr, tt.wantKey) {
				t.Errorf("ai_key_env: exit %d, stderr %q; want 2, %q and no secret", r.code, r.stderr, tt.wantKey)
			}
			if _, err := os.Stat(f.home.Paths().SettingsFile()); !os.IsNotExist(err) {
				t.Errorf("settings.toml was written: %v", err)
			}

			r = f.run(nil, "settings", "set", "ai_model", "bad\nvalue")
			if r.code != 2 || !strings.Contains(r.stderr, tt.wantModel) {
				t.Errorf("ai_model: exit %d, stderr %q; want 2 and %q", r.code, r.stderr, tt.wantModel)
			}
		})
	}
}
