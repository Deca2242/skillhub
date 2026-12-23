package text

import (
	"errors"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// useSpanish makes sure a test that checks the Spanish text starts from it.
func useSpanish(t *testing.T) {
	t.Helper()
	UseLanguage("es")
}

func TestEnglishFormatFunctionsOfGroupB(t *testing.T) {
	useEnglish(t)

	if got, want := Installs(48213), "48,213"; got != want {
		t.Errorf("Installs(48213) = %q, want %q", got, want)
	}
	if got, want := Installs(1204), "1,204"; got != want {
		t.Errorf("Installs(1204) = %q, want %q", got, want)
	}
	if got, want := Installs(87), "87"; got != want {
		t.Errorf("Installs(87) = %q, want %q", got, want)
	}

	err := &app.CatalogError{Kind: app.ErrCatalogHTTP, Status: 503}
	msg, ok := CatalogError(err)
	if !ok || msg != "skills.sh responded with an error (HTTP 503); try again later" {
		t.Errorf("CatalogError = %q, %v", msg, ok)
	}
	if got := CatalogMark(app.CatalogEntry{Installable: true, InstallSource: "https://site@x"}); got != "website (not GitHub)" {
		t.Errorf("CatalogMark(website) = %q", got)
	}
	if got := CatalogMark(app.CatalogEntry{}); got != "unsupported" {
		t.Errorf("CatalogMark(unsupported) = %q", got)
	}

	if got, want := RecoverLeftovers(1, true), "There was no interrupted operation; incomplete leftovers were removed: 1 incomplete snapshot and the copy of an unfinished install.\n"; got != want {
		t.Errorf("RecoverLeftovers = %q, want %q", got, want)
	}
	if got, want := RecoverNote("lock entry removed by another tool; not recreated"), "another tool removed the lock entry; it was not created again"; got != want {
		t.Errorf("RecoverNote = %q, want %q", got, want)
	}

	if got, want := Step(app.Step{Kind: "lockAdd", Name: "alpha"}), "add the entry “alpha” to the lock"; got != want {
		t.Errorf("Step = %q, want %q", got, want)
	}
	if got, want := State(domain.StateUpdateAvailable), "update available"; got != want {
		t.Errorf("State = %q, want %q", got, want)
	}
	if got, want := Title(app.Proposal{Request: app.Request{Action: app.ActionEnable, Key: "alpha"}}), "Enable alpha"; got != want {
		t.Errorf("Title = %q, want %q", got, want)
	}
	if got, want := UnknownTheme("x", []string{"design", "testing"}), `The theme "x" does not exist. The themes are: design, testing.`; got != want {
		t.Errorf("UnknownTheme = %q, want %q", got, want)
	}
	if got, want := ThemesSet("alpha", []string{"design"}), "The themes of alpha are now: Design & UI.\n"; got != want {
		t.Errorf("ThemesSet = %q, want %q", got, want)
	}
}

func TestEnglishRefusalsOfGroupB(t *testing.T) {
	useEnglish(t)
	refuse := func(kind error, req app.Request, related ...string) string {
		t.Helper()
		msg, ok := Refusal(&app.RefusalError{Kind: kind, Err: errors.New("x"), Related: related}, req)
		if !ok {
			t.Fatalf("Refusal(%v) is not a refusal", kind)
		}
		return msg
	}
	if got, want := refuse(app.ErrNothingToUndo, app.Request{}), "there is nothing to undo"; got != want {
		t.Errorf("fixed refusal = %q, want %q", got, want)
	}
	if got, want := refuse(app.ErrAlreadyDisabled, app.Request{Key: "alpha"}), "“alpha” is already disabled"; got != want {
		t.Errorf("key refusal = %q, want %q", got, want)
	}
	if got, want := refuse(app.ErrNeighbourParked, app.Request{Key: "a"}, "b", "c"),
		"“a” cannot go back to its position in the lock yet: its neighbour b, c is also disabled, and entries come back in the reverse of the order they left. Enable b, c first with “skillhub skills enable b” and “skillhub skills enable c”"; got != want {
		t.Errorf("neighbour refusal = %q, want %q", got, want)
	}
}

func TestEnglishCLITextsOfGroupB(t *testing.T) {
	useEnglish(t)
	if CLIMsgConfirmYN != " [y/N] " {
		t.Errorf("CLIMsgConfirmYN = %q", CLIMsgConfirmYN)
	}
	if !strings.HasPrefix(CLIUsageTemplate, "Usage:") {
		t.Errorf("CLIUsageTemplate starts with %q", CLIUsageTemplate[:10])
	}
	if got, want := CLIFlagJSON, "JSON output"; got != want {
		t.Errorf("CLIFlagJSON = %q, want %q", got, want)
	}
	if got, want := InstallUse, "install (<source> | --from-lock <path>) [--to <agent>...] [--dry-run] [--yes --plan <id>]"; got != want {
		t.Errorf("InstallUse = %q, want %q", got, want)
	}
	if got, want := TUIMsgConfirmApplyPrompt, "Apply this update? (y/n)"; got != want {
		t.Errorf("TUIMsgConfirmApplyPrompt = %q, want %q", got, want)
	}
	// Texts that are the same in both languages keep their value.
	if RemoveUse != "remove <skill> [--allow-provider] [--dry-run] [--yes --plan <id>]" {
		t.Errorf("RemoveUse = %q", RemoveUse)
	}
	// pflag's English error prefixes are matched and kept as they are.
	for _, p := range CLIFlagErrorPrefixes {
		if p[0] != p[1] {
			t.Errorf("prefix %q must stay as pflag writes it, got %q", p[0], p[1])
		}
	}
	// Format verbs stay in the same order and number.
	if got := strings.Count(CLIFmtPlanRow, "%s"); got != 5 {
		t.Errorf("CLIFmtPlanRow has %d verbs, want 5", got)
	}
}

func TestSpanishOfGroupBIsUnchangedAndComesBack(t *testing.T) {
	UseLanguage("en")
	UseLanguage("es")
	if got, want := Installs(48213), "48 213"; got != want {
		t.Errorf("Installs(48213) = %q, want %q", got, want)
	}
	if got, want := Installs(1204), "1204"; got != want {
		t.Errorf("Installs(1204) = %q, want %q", got, want)
	}
	if got, want := CLIMsgConfirmYN, " [s/N] "; got != want {
		t.Errorf("CLIMsgConfirmYN = %q, want %q", got, want)
	}
	if got, want := Step(app.Step{Kind: "lockAdd", Name: "alpha"}), "añadir la entrada «alpha» al lock"; got != want {
		t.Errorf("Step = %q, want %q", got, want)
	}
	if got, want := State(domain.StateUpdateAvailable), "actualización disponible"; got != want {
		t.Errorf("State = %q, want %q", got, want)
	}
	if got, want := RecoverLeftovers(1, true), "No había ninguna operación interrumpida; se eliminaron restos incompletos: 1 snapshot incompleto y la copia de una instalación sin terminar.\n"; got != want {
		t.Errorf("RecoverLeftovers = %q, want %q", got, want)
	}
	msg, _ := Refusal(&app.RefusalError{Kind: app.ErrAlreadyDisabled, Err: errors.New("x")}, app.Request{Key: "alpha"})
	if want := "«alpha» ya está desactivada"; msg != want {
		t.Errorf("Refusal = %q, want %q", msg, want)
	}
	if got, want := InstallUse, "install (<origen> | --from-lock <ruta>) [--to <harness>...] [--dry-run] [--yes --plan <id>]"; got != want {
		t.Errorf("InstallUse = %q, want %q", got, want)
	}
	useSpanish(t)
}
