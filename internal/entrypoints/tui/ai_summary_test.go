package tui_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/openaicompat"
	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// The AI summary on the Skills tab (docs/design-v3.md section 8, A2 of
// odd/tasks/beta-insights-plan.md): s asks for the selected skill, n for all
// of them. Every test talks to the curl shim, never to a service.

const tuiAILine = "Escribe pruebas de Go con tablas, cobertura y archivos golden."

func tuiCompletion(summary string) string {
	content, _ := json.Marshal(`{"summary":"` + summary + `"}`)
	return `{"choices":[{"message":{"role":"assistant","content":` + string(content) + `},"finish_reason":"stop"}]}`
}

// aiMachine is the realistic machine with the AI summary wired as
// cmd/skillhub wires it, over the real process runner and the curl shim.
func aiMachine(t *testing.T, configured bool) (*machine, *testsupport.CurlShim) {
	t.Helper()
	mc := newMachine(t)
	addRealisticSkills(mc)
	return mc, wireAI(t, mc, configured)
}

// wireAI gives mc the AI summary over the curl shim and, when configured, a
// loopback address and a model.
func wireAI(t *testing.T, mc *machine, configured bool) *testsupport.CurlShim {
	t.Helper()
	shim := testsupport.NewCurlShim(t)
	shim.Respond(200, tuiCompletion(tuiAILine))
	mc.deps = func(d *app.Deps) {
		d.AI = app.AI{
			New: func(baseURL, model, keyEnv string) (app.Summarizer, error) {
				c, err := openaicompat.New(proc.New(), openaicompat.Config{BaseURL: baseURL, Model: model, KeyEnv: keyEnv}, shim.LookupEnv)
				if err != nil {
					return nil, err
				}
				return c, nil
			},
			CheckBaseURL: openaicompat.CheckBaseURL,
			CheckKeyEnv:  openaicompat.CheckKeyEnv,
		}
		d.AINotice = statefile.New(d.Paths)
		d.Language = text.Language()
	}
	if configured {
		mc.h.WriteFile(".config/skillhub/settings.toml", "ai_base_url = \"http://127.0.0.1:11434/v1\"\nai_model = \"local-model\"\n")
	}
	return shim
}

func openOnGoTesting(t *testing.T, mc *machine) *tui.Model {
	t.Helper()
	m := openSized(t, mc.newApp(), 160, 120)
	selectSkill(t, m, "go-testing")
	return m
}

func noticeFile(mc *machine) string {
	return filepath.Join(mc.p.StateDir(), statefile.AINoticeFileName)
}

// With the option off, s says how to turn it on and runs nothing; the footer
// does not offer it.
func TestSWithTheAIOffRunsNothing(t *testing.T) {
	mc, shim := aiMachine(t, false)
	m := openOnGoTesting(t, mc)
	if strings.Contains(screen(m), text.TUIKeyAISummary) {
		t.Errorf("the footer offers the AI while it is off:\n%s", screen(m))
	}
	before := screen(m)
	pressRun(m, "s")
	pressRun(m, "n")
	if after := screen(m); after != before {
		t.Errorf("s and n with the AI off changed the screen, like an announced key would:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if n := len(shim.Calls()); n != 0 {
		t.Errorf("curl ran %d times with the option off", n)
	}
	if _, err := os.Stat(mc.p.InsightsFile()); !os.IsNotExist(err) {
		t.Errorf("insights.json was written: %v", err)
	}
}

// s shows the notice first: what is sent and where. n cancels it and runs
// nothing, and nothing is remembered.
func TestTheNoticeComesFirstAndNCancelsIt(t *testing.T) {
	mc, shim := aiMachine(t, true)
	m := openOnGoTesting(t, mc)
	if !strings.Contains(screen(m), text.TUIKeyAISummary) || !strings.Contains(screen(m), text.TUIKeyAISummaryAll) {
		t.Errorf("the footer does not offer the AI while it is on:\n%s", screen(m))
	}
	pressRun(m, "s")
	scr := screen(m)
	for _, want := range []string{text.AINoticeTitle(), "http://127.0.0.1:11434/v1/chat/completions", "local-model", "primer párrafo", "un servicio local", text.AINoticeQuestion, text.TUIAIConfirmKeys} {
		if !strings.Contains(scr, want) {
			t.Errorf("the notice lacks %q:\n%s", want, scr)
		}
	}
	pressRun(m, "n")
	scr = screen(m)
	if strings.Contains(scr, text.AINoticeTitle()) || !strings.Contains(scr, text.TUIAICanceled) {
		t.Errorf("n did not cancel the notice:\n%s", scr)
	}
	if n := len(shim.Calls()); n != 0 {
		t.Errorf("curl ran %d times though the notice was cancelled", n)
	}
	if _, err := os.Stat(noticeFile(mc)); !os.IsNotExist(err) {
		t.Errorf("a cancelled notice was remembered: %v", err)
	}
}

// Accepting the notice sends one request; the line replaces the automatic one
// and is saved with source ai. s again reuses it without a request, and the
// notice is not shown twice.
func TestAcceptingSummarizesOnceAndReuses(t *testing.T) {
	mc, shim := aiMachine(t, true)
	m := openOnGoTesting(t, mc)
	pressRun(m, "s")
	pressRun(m, "s")
	if n := len(shim.Calls()); n != 1 {
		t.Fatalf("curl ran %d times, want once", n)
	}
	args := strings.Join(shim.Calls()[0].Args, " ")
	if !strings.Contains(args, "--proto =http") || !strings.Contains(args, "--noproxy *") {
		t.Errorf("a loopback address without the http-only, no-proxy options: %s", args)
	}
	scr := screen(m)
	if !strings.Contains(scr, tuiAILine) {
		t.Errorf("the AI line is not shown:\n%s", scr)
	}
	data, _ := os.ReadFile(mc.p.InsightsFile())
	if !strings.Contains(string(data), `"summary_source": "ai"`) {
		t.Errorf("insights.json = %s", data)
	}
	pressRun(m, "s")
	if strings.Contains(screen(m), text.AINoticeTitle()) {
		t.Errorf("the notice was shown again:\n%s", screen(m))
	}
	if n := len(shim.Calls()); n != 1 {
		t.Errorf("s on a summarized skill called curl again: %d calls", n)
	}
	if !strings.Contains(screen(m), "no se volvió a pedir") {
		t.Errorf("s on a summarized skill does not say it was reused:\n%s", screen(m))
	}
}

// n says how many skills it will send and asks first; n sends nothing, s
// sends one request per pending skill.
func TestNAsksWithTheCount(t *testing.T) {
	mc, shim := aiMachine(t, true)
	a := mc.newApp()
	inv, err := a.Inventory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	n := len(a.AIPending(inv.Skills))
	if n < 2 {
		t.Fatalf("the machine has %d pending skills, want several", n)
	}
	m := openSized(t, mc.newApp(), 160, 120)
	pressRun(m, "n")
	if want := fmt.Sprintf("Se resumirán %d skills con IA", n); !strings.Contains(screen(m), want) {
		t.Errorf("n does not say %q:\n%s", want, screen(m))
	}
	pressRun(m, "esc")
	if got := len(shim.Calls()); got != 0 {
		t.Fatalf("a declined batch ran curl %d times", got)
	}
	pressRun(m, "n")
	pressRun(m, "s")
	if got := len(shim.Calls()); got != n {
		t.Errorf("the batch ran curl %d times, want %d", got, n)
	}
	if !strings.Contains(screen(m), fmt.Sprintf("Listo: %d skills resumidas con IA.", n)) {
		t.Errorf("the batch does not say it is done:\n%s", screen(m))
	}
	pressRun(m, "n")
	if !strings.Contains(screen(m), text.TUIAIAllDone()) || len(shim.Calls()) != n {
		t.Errorf("n with nothing pending: calls %d\n%s", len(shim.Calls()), screen(m))
	}
}

// An answer that is not one valid summary is discarded and told; nothing is
// saved.
func TestAnInvalidAnswerIsDiscardedInTheTUI(t *testing.T) {
	mc, shim := aiMachine(t, true)
	shim.Respond(200, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"1","type":"function","function":{"name":"shell","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
	m := openOnGoTesting(t, mc)
	pressRun(m, "s")
	pressRun(m, "s")
	if !strings.Contains(screen(m), "el modelo intentó usar herramientas") {
		t.Errorf("the refusal is not told:\n%s", screen(m))
	}
	if data, err := os.ReadFile(mc.p.InsightsFile()); err == nil && strings.Contains(string(data), "summary") {
		t.Errorf("a refused answer was saved:\n%s", data)
	}
}
