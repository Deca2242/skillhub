package text_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

func TestUnreadWarningSaysWhatCouldNotBeRead(t *testing.T) {
	got := text.UnreadWarning(app.ReadWarning{Path: "/home/u/.codex/skills"})
	if got != "No se pudo leer /home/u/.codex/skills." {
		t.Errorf("UnreadWarning = %q", got)
	}
	got = text.UnreadWarning(app.ReadWarning{Path: "/home/u/.agents/skills/x", Vanished: true})
	if got != "No se pudo leer /home/u/.agents/skills/x: desapareció mientras se leía." {
		t.Errorf("UnreadWarning(vanished) = %q", got)
	}
}

func TestUnreadWarningEscapesThirdPartyText(t *testing.T) {
	got := text.UnreadWarning(app.ReadWarning{Path: "/h/\x1b[31mevil\nline"})
	if strings.ContainsAny(got, "\x1b\n") {
		t.Errorf("UnreadWarning kept a control character: %q", got)
	}
}

func TestUnreadRefusalNamesThePathsAndWhyNothingWasDone(t *testing.T) {
	req := app.Request{Action: app.ActionDisable, Key: "alpha"}
	err := &app.RefusalError{Kind: app.ErrUnreadable, Err: errors.New("cause"), Related: []string{"/h/.codex/skills", "/h/.agents/skills"}}
	for name, f := range map[string]func(error, app.Request) (string, bool){"CLI": text.Refusal, "TUI": text.TUIRefusal} {
		msg, ok := f(err, req)
		if !ok {
			t.Fatalf("%s: no message", name)
		}
		for _, want := range []string{"No se pudo leer /h/.codex/skills, /h/.agents/skills", "no se cambió nada"} {
			if !strings.Contains(msg, want) {
				t.Errorf("%s: %q does not contain %q", name, msg, want)
			}
		}
	}
}

func TestUnreadNoteExplainsWhyThereAreNoActions(t *testing.T) {
	if !strings.Contains(text.UnreadNote, "sí se leyó") || !strings.Contains(text.UnreadNote, "acciones") {
		t.Errorf("UnreadNote = %q", text.UnreadNote)
	}
}

func TestUnreadWarningGivesTheCauseWhenKnown(t *testing.T) {
	got := text.UnreadWarning(app.ReadWarning{Path: "/h/clone", Cause: "dubious ownership"})
	if got != "No se pudo leer /h/clone: dubious ownership." {
		t.Errorf("UnreadWarning = %q", got)
	}
}

// The refusal does not blame permissions: the cause may be anything, such as
// a repository git refuses to read.
func TestUnreadRefusalDoesNotAdviseAboutPermissions(t *testing.T) {
	err := &app.RefusalError{Kind: app.ErrUnreadable, Err: errors.New("cause"), Related: []string{"/h/clone"}}
	msg, _ := text.Refusal(err, app.Request{})
	if strings.Contains(strings.ToLower(msg), "permiso") {
		t.Errorf("the refusal advises about permissions: %q", msg)
	}
	if !strings.Contains(msg, "no se cambió nada") {
		t.Errorf("msg = %q", msg)
	}
}
