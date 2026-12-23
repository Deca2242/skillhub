package text_test

import (
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/toggle"
	"github.com/Deca2242/skillhub/internal/updates"
)

// The TUI shows the same words as the CLI, and a reserved key is told as an
// install refusal only when installing.
func TestTheNewRefusalsInBothLanguages(t *testing.T) {
	t.Cleanup(func() { text.UseLanguage("es") })
	install := app.Request{Action: app.ActionInstall}
	for _, tt := range []struct {
		name   string
		err    *app.RefusalError
		req    app.Request
		es, en string
	}{
		{
			"reserved key on install", &app.RefusalError{Kind: app.ErrForeignZone, Err: toggle.ErrForeignZone}, install,
			"skillhub no puede gestionar una skill con esa clave: su carpeta o su enlace quedaría en una zona reservada; no se instaló nada",
			"skillhub cannot manage a skill with that key: its folder or its link would be in a reserved zone; nothing was installed",
		},
		{
			"foreign zone elsewhere", &app.RefusalError{Kind: app.ErrForeignZone, Err: toggle.ErrForeignZone}, app.Request{Action: app.ActionDisable},
			"la skill está en una zona que skillhub nunca toca (synced/, un plugin, .system, _shared/ o gentle-ai); solo se informa",
			"the skill is in a zone that skillhub never touches (synced/, a plugin, .system, _shared/ or gentle-ai); it is only reported",
		},
		{
			"agents link", &app.RefusalError{Kind: app.ErrAgentsLink, Err: engine.ErrAgentsLink}, install,
			"~/.agents, o una de sus carpetas (skills o .skillhub), es un enlace que no lleva a una carpeta. Revisa a dónde apunta y corrígelo. Si quedó una operación sin terminar, recupérala después.",
			"~/.agents, or one of its folders (skills or .skillhub), is a link that does not lead to a folder. Check where it points and fix it. If an operation was left unfinished, recover it afterwards.",
		},
		{
			"damaged record", &app.RefusalError{Kind: app.ErrDamagedRecord, Err: updates.ErrInvalidSnapshotID, Related: []string{"../.."}}, app.Request{},
			"el registro de la operación interrumpida está dañado: su id de snapshot «../..» no es válido. No se recuperó la operación. Revisa state.json en la carpeta de estado de skillhub.",
			"the record of the interrupted operation is damaged: its snapshot id “../..” is not valid. The operation was not recovered. Check state.json in the skillhub state folder.",
		},
		{
			"linked outside store", &app.RefusalError{Kind: app.ErrLinkedOutside, Err: toggle.ErrLinkedOutside}, app.Request{Action: app.ActionDisable, Key: "ext"},
			"la carpeta de «ext» es un enlace hacia otro lugar; skillhub no la gestiona y no se cambió nada",
			"the folder of “ext” is a link to another place; skillhub does not manage it and nothing was changed",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for lang, want := range map[string]string{"es": tt.es, "en": tt.en} {
				text.UseLanguage(lang)
				for surface, refusal := range map[string]func(error, app.Request) (string, bool){"cli": text.Refusal, "tui": text.TUIRefusal} {
					if got, ok := refusal(tt.err, tt.req); !ok || got != want {
						t.Errorf("%s %s = %q, %t; want %q", lang, surface, got, ok, want)
					}
				}
			}
		})
	}
}

func TestAIInvalidSettingHidesKeyEnvValue(t *testing.T) {
	t.Cleanup(func() { text.UseLanguage("es") })
	const secret = "sk-pasted-secret-98765"
	for _, tt := range []struct {
		lang   string
		key    string
		value  string
		reason string
		want   string
	}{
		{"es", app.KeyAIKeyEnv, secret, "bad_key_env", "valor no válido para ai_key_env: ai_key_env no es un nombre de variable válido"},
		{"en", app.KeyAIKeyEnv, secret, "bad_key_env", "invalid value for ai_key_env: ai_key_env is not a valid variable name"},
		{"es", app.KeyAIKeyEnv, secret, "", "valor no válido para ai_key_env"},
		{"en", app.KeyAIKeyEnv, secret, "", "invalid value for ai_key_env"},
		{"es", app.KeyAIModel, "bad\nvalue", "", "valor no válido para ai_model: «bad\\nvalue»"},
		{"en", app.KeyAIModel, "bad\nvalue", "", "invalid value for ai_model: “bad\\nvalue”"},
		{"es", app.KeyAIBaseURL, "https://user:hunter2@api.example.test/v1", "bad_url", "valor no válido para ai_base_url: «https://api.example.test/v1»: la dirección no está permitida (https, o http solo a 127.0.0.1 o [::1], sin credenciales)"},
	} {
		t.Run(tt.lang+"/"+tt.key+"/"+tt.reason, func(t *testing.T) {
			text.UseLanguage(tt.lang)
			got := text.AIInvalidSetting(tt.key, tt.value, tt.reason)
			if got != tt.want {
				t.Errorf("AIInvalidSetting(%q, %q, %q) = %q; want %q", tt.key, tt.value, tt.reason, got, tt.want)
			}
			if tt.key == app.KeyAIKeyEnv && strings.Contains(got, secret) {
				t.Errorf("AIInvalidSetting leaked ai_key_env value: %q", got)
			}
		})
	}
}
