package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/teatest/v2"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

const (
	tuiSite     = "https://uizze.sh/.well-known/agent-skills/"
	tuiSiteMD   = "---\nname: ui-taste\ndescription: Taste for UI.\n---\n\nUse taste.\n"
	tuiSiteNext = "---\nname: ui-taste\ndescription: Taste for UI.\n---\n\nUse better taste.\n"
)

// webFixture is a home whose only skill is ui-taste, installed from a fake
// website, and the app that sees it.
type webFixture struct {
	*fixture
	web *fakes.Web
	app *app.App
	// height of the screen; tall enough to show a whole review.
	height int
}

func newWebFixture(t *testing.T) *webFixture {
	t.Helper()
	w := &webFixture{fixture: newFixture(t), web: fakes.NewWeb(), height: 60}
	w.web.Serve(tuiSite+"index.json", []byte(`{"skills":[{"name":"ui-taste","description":"Taste for UI.","files":["SKILL.md"]}]}`))
	w.publishSite(tuiSiteMD)
	w.app = w.newAppWithDeps(func(d *app.Deps) {
		p := w.home.Paths()
		d.Web = w.web
		lock := skillslock.New(p, d.Files)
		d.Lock, d.ManagedLock = lock, lock
		d.Links = fsadapter.NewLinkOps(p.Guard())
		d.ProcDir = t.TempDir()
	})
	if err := os.MkdirAll(w.home.Path(".claude/skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	rev, err := w.app.ResolveInstall(t.Context(), "https://uizze.sh@ui-taste")
	if err != nil {
		t.Fatal(err)
	}
	prop, err := w.app.PlanInstall(t.Context(), rev, []string{"claude-code"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.app.ApplyPlan(t.Context(), prop.Request, prop.PlanID); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *webFixture) publishSite(md string) { w.web.Serve(tuiSite+"ui-taste/SKILL.md", []byte(md)) }

// checked opens the TUI at width on the Updates tab after checking next.
func (w *webFixture) checked(next string, width int) *tui.Model {
	w.t.Helper()
	w.publishSite(next)
	if res, err := w.app.Check(w.t.Context(), app.CheckOptions{}); err != nil || res.Failed {
		w.t.Fatalf("check: %v %+v", err, res.Report.Targets)
	}
	m := openSized(w.t, w.app, width, w.height)
	pressRun(m, "2")
	return m
}

func (w *webFixture) edit() {
	w.t.Helper()
	p := filepath.Join(w.home.Paths().StoreDir(), "ui-taste", "SKILL.md")
	if err := os.WriteFile(p, []byte(tuiSiteMD+"mine\n"), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *webFixture) installed() string {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.home.Paths().StoreDir(), "ui-taste", "SKILL.md"))
	if err != nil {
		w.t.Fatal(err)
	}
	return string(data)
}

// onScreen compares the screen with its words joined, so wrapping does not
// hide them.
func onScreen(t *testing.T, m *tui.Model, wants ...string) {
	t.Helper()
	got := strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(screen(m))), " ")
	for _, want := range wants {
		if !strings.Contains(got, strings.Join(strings.Fields(want), " ")) {
			t.Errorf("screen lacks %q:\n%s", want, screen(m))
		}
	}
}

func notOnScreen(t *testing.T, m *tui.Model, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(screen(m), b) {
			t.Errorf("screen shows %q:\n%s", b, screen(m))
		}
	}
}

// The list, the review, the confirmation, History and z of a website skill
// work as a GitHub one's, naming the site where a commit would be.
func TestWebsiteUpdateInTheTUI(t *testing.T) {
	w := newWebFixture(t)
	m := w.checked(tuiSiteNext, 100)
	onScreen(t, m, "ui-taste", "Lo que publica hoy el sitio web uizze.sh.")
	notOnScreen(t, m, "sha256:", "a la .")

	pressRun(m, "enter")
	onScreen(t, m, "al sitio web uizze.sh (árbol ", "El sitio no publica commits: apruebas exactamente el contenido que se muestra.",
		"Vista: instalada → sitio web", "+Use better taste.")
	notOnScreen(t, m, "commit (", "upstream", "sha256:")

	pressRun(m, "a")
	onScreen(t, m, "Se instala lo que publica hoy el sitio web (1 archivo(s) cambian).", "El sitio no publica commits")
	pressRun(m, "v")
	onScreen(t, m, "(sitio web uizze.sh)")
	notOnScreen(t, m, "(commit ")
	pressRun(m, "y")
	if got := w.installed(); got != tuiSiteNext {
		t.Fatalf("installed = %q\n%s", got, screen(m))
	}

	pressRun(m, "h")
	onScreen(t, m, "sitio web uizze.sh")
	notOnScreen(t, m, "sha256:")

	pressRun(m, "z")
	pressRun(m, "y")
	if got := w.installed(); got != tuiSiteMD {
		t.Fatalf("after undo = %q\n%s", got, screen(m))
	}
}

func TestWebsiteUpdateSkipAndApplyAllInTheTUI(t *testing.T) {
	t.Run("skip", func(t *testing.T) {
		w := newWebFixture(t)
		m := w.checked(tuiSiteNext, 100)
		pressRun(m, "o")
		onScreen(t, m, text.TUIStatusUpdateSkipped)
		if c, err := w.app.Candidates(); err != nil || len(c) != 0 {
			t.Errorf("candidates = %+v, %v", c, err)
		}
	})
	t.Run("apply all", func(t *testing.T) {
		w := newWebFixture(t)
		m := w.checked(tuiSiteNext, 100)
		pressRun(m, "t")
		onScreen(t, m, "El sitio no publica commits")
		pressRun(m, "y")
		if got := w.installed(); got != tuiSiteNext {
			t.Errorf("installed = %q\n%s", got, screen(m))
		}
	})
}

func TestEditedWebsiteSkillReviewInTheTUI(t *testing.T) {
	w := newWebFixture(t)
	w.edit()
	m := w.checked(tuiSiteNext, 100)
	pressRun(m, "enter")
	onScreen(t, m, "Esta skill tiene cambios tuyos", "lo que publica hoy el sitio web", "-mine")
	notOnScreen(t, m, "del autor", "registrada", "sha256:", "cambiar vista")
	pressRun(m, "a")
	pressRun(m, "v")
	onScreen(t, m, "lo que publica hoy el sitio web (se guarda una copia permanente)")
	notOnScreen(t, m, "del autor")
}

// The check run from the TUI words the failure of a website next to the
// skill; no raw English error.
func TestCheckFailureOfAWebsiteInTheTUI(t *testing.T) {
	w := newWebFixture(t)
	w.web.Serve(tuiSite+"index.json", []byte("<html>"))
	w.web.Serve("https://uizze.sh/.well-known/skills/index.json", []byte("<html>"))
	m := openSized(t, w.app, 100, 30)
	pressRun(m, "2")
	pressRun(m, "r")
	onScreen(t, m, "ui-taste — falló la revisión", "el sitio web ya no publica su lista de skills")
	notOnScreen(t, m, "well-known skills index")
}

func TestWebsiteSkillDetailInTheTUI(t *testing.T) {
	w := newWebFixture(t)
	w.web.Serve(tuiSite+"index.json", []byte(`{"skills":[{"name":"other","description":"x","files":["SKILL.md"]}]}`))
	if _, err := w.app.Check(t.Context(), app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	m := openSized(t, w.app, 100, 50)
	selectSkill(t, m, "ui-taste")
	onScreen(t, m, "El sitio web ya no publica esta skill.")
	pressRun(m, "enter")
	onScreen(t, m, "Sitio web (no es GitHub): uizze.sh")
	notOnScreen(t, m, "Repositorio:", "Hash del lock", "repositorio de origen")
}

func TestWebsiteTextIsEscapedInTheTUI(t *testing.T) {
	w := newWebFixture(t)
	m := w.checked(tuiSiteNext+"\x1b]0;owned\x07\n", 100)
	pressRun(m, "enter")
	if strings.ContainsAny(m.View().Content, "\x07") {
		t.Errorf("the review prints control characters:\n%q", m.View().Content)
	}
	onScreen(t, m, `\x1b]0;owned\a`)
}

func TestGoldenWebsiteUpdates(t *testing.T) {
	for _, width := range []int{80, 100} {
		t.Run(fmt.Sprintf("List%d", width), func(t *testing.T) {
			w := newWebFixture(t)
			w.height = 30
			m := w.checked(tuiSiteNext, width)
			teatest.RequireEqualOutput(t, []byte(screen(m)))
		})
		t.Run(fmt.Sprintf("Review%d", width), func(t *testing.T) {
			w := newWebFixture(t)
			w.height = 30
			m := w.checked(tuiSiteNext, width)
			pressRun(m, "enter")
			teatest.RequireEqualOutput(t, []byte(screen(m)))
		})
		t.Run(fmt.Sprintf("Edited%d", width), func(t *testing.T) {
			w := newWebFixture(t)
			w.edit()
			w.height = 30
			m := w.checked(tuiSiteNext, width)
			pressRun(m, "enter")
			teatest.RequireEqualOutput(t, []byte(screen(m)))
		})
	}
}
