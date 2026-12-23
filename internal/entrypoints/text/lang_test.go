package text

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
)

// requireCompleteEnglish is the switch that turns the English catalog from
// "in progress" into "must be complete". While it is false, the tests below
// only list what is still missing; E1d (or whoever closes the translation)
// sets it to true and the list must be empty.
const requireCompleteEnglish = true

// useEnglish switches the catalog for one test and restores Spanish after it.
func useEnglish(t *testing.T) {
	t.Helper()
	UseLanguage("en")
	t.Cleanup(func() { UseLanguage("es") })
}

func TestLanguageFrom(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}
	tests := []struct {
		name    string
		setting string
		vars    map[string]string
		want    string
	}{
		{"explicit es wins over an English locale", "es", map[string]string{"LANG": "en_US.UTF-8"}, "es"},
		{"explicit en wins over a Spanish locale", "en", map[string]string{"LANG": "es_ES.UTF-8"}, "en"},
		{"explicit value is trimmed and case-insensitive", " EN ", map[string]string{"LANG": "es_ES.UTF-8"}, "en"},
		{"no setting, Spanish LANG", "", map[string]string{"LANG": "es_MX.UTF-8"}, "es"},
		{"no setting, English LANG", "", map[string]string{"LANG": "en_US.UTF-8"}, "en"},
		{"no setting, other language", "", map[string]string{"LANG": "fr_FR.UTF-8"}, "en"},
		{"no setting, nothing set", "", nil, "en"},
		{"no setting, C locale", "", map[string]string{"LANG": "C"}, "en"},
		{"LC_ALL beats LC_MESSAGES and LANG", "", map[string]string{"LC_ALL": "en_US", "LC_MESSAGES": "es_ES", "LANG": "es_ES"}, "en"},
		{"LC_MESSAGES beats LANG", "", map[string]string{"LC_MESSAGES": "es_ES", "LANG": "en_US"}, "es"},
		{"empty LC_ALL is skipped", "", map[string]string{"LC_ALL": "", "LANG": "es_ES"}, "es"},
		{"a bare es", "", map[string]string{"LANG": "es"}, "es"},
		{"a locale that only contains es is not Spanish", "", map[string]string{"LANG": "ast_ES"}, "en"},
		{"an unknown setting falls back to the environment", "fr", map[string]string{"LANG": "es_ES"}, "es"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := LanguageFrom(tc.setting, env(tc.vars)); got != tc.want {
				t.Errorf("LanguageFrom(%q, %v) = %q, want %q", tc.setting, tc.vars, got, tc.want)
			}
		})
	}
}

func TestSpanishIsTheDefaultCatalog(t *testing.T) {
	if got := Language(); got != "es" {
		t.Fatalf("Language() = %q at start, want es", got)
	}
	if got := ThemeLabel("design"); got != "Diseño e interfaz" {
		t.Errorf("ThemeLabel(design) = %q, want the Spanish label", got)
	}
}

func TestUseLanguageSwitchesVariablesMapsAndFormats(t *testing.T) {
	useEnglish(t)
	if got := Language(); got != "en" {
		t.Errorf("Language() = %q, want en", got)
	}
	if got, want := ThemeLabel("design"), "Design & UI"; got != want {
		t.Errorf("ThemeLabel(design) = %q, want %q", got, want)
	}
	if got := ThemeLabel("made-up"); got != "made-up" {
		t.Errorf("an unknown theme id must be shown as it is, got %q", got)
	}
	if got, want := UnreadNote, "What could be read is shown. Meanwhile, no actions that depend on what could not be read are offered."; got != want {
		t.Errorf("UnreadNote = %q, want %q", got, want)
	}
	if got, want := TUIUnreadMore(3), "… and 3 more"; got != want {
		t.Errorf("TUIUnreadMore(3) = %q, want %q", got, want)
	}
	if got, want := UnreadWarning(app.ReadWarning{Path: "/a", Vanished: true}), "Could not read /a: it disappeared while it was being read."; got != want {
		t.Errorf("UnreadWarning(vanished) = %q, want %q", got, want)
	}
}

func TestUseLanguageBackToSpanishRestoresEverything(t *testing.T) {
	UseLanguage("en")
	UseLanguage("es")
	if got := ThemeLabel("design"); got != "Diseño e interfaz" {
		t.Errorf("ThemeLabel(design) after en then es = %q", got)
	}
	if got := TUIUnreadMore(3); got != "… y 3 más" {
		t.Errorf("TUIUnreadMore(3) after en then es = %q", got)
	}
	if !strings.HasPrefix(UnreadNote, "Se muestra lo que sí se leyó") {
		t.Errorf("UnreadNote after en then es = %q", UnreadNote)
	}
}

func TestUseLanguageIgnoresAnUnknownLanguage(t *testing.T) {
	useEnglish(t)
	UseLanguage("fr")
	if got := Language(); got != "es" {
		t.Errorf("an unknown language must select Spanish, got %q", got)
	}
}

// translatedFiles are the files of this package whose texts are fully
// translated; each must stay without pending texts. Add a file here when its
// translation is complete.
var translatedFiles = []string{"capabilities.go", "catalog.go", "copy.go", "interrupt.go", "lockinstall.go", "tui_lockinstall.go", "tui_copy.go", "cli_inline.go", "cli_messages.go", "manage.go", "recover.go", "safe.go", "similar.go", "skillshow.go", "skillthemes.go", "text.go", "themes.go", "tui_activity.go", "tui_capabilities.go", "tui_catalog.go", "tui_compare.go", "tui_document.go", "tui_inline.go", "tui_manage.go", "tui_messages.go", "tui_nav.go", "tui_plain.go", "tui_search.go", "tui_themes.go", "tui_updates.go", "tui_visibility.go", "tui_weight.go", "unread.go", "web.go", "weight.go"}

// notUserText lists package-level names whose string literals are not texts
// the user reads. Each entry says why.
var notUserText = map[string]string{}

// notUserLiterals lists literals inside functions that are not texts the user
// reads (formats of data, not words). Each entry says why.
var notUserLiterals = map[string]string{
	"lockAdd":        "a plan step kind",
	"lockRemove":     "a plan step kind",
	"lockRemoveLast": "a plan step kind",
}

// helpers are the functions that choose between a Spanish and an English
// literal when called, so a literal that is their argument is translated.
var helpers = map[string]bool{"tr": true, "trFixed": true, "trKey": true}

var (
	idLike    = regexp.MustCompile(`^[a-z0-9_.:/\-\[\]<>=,|#@+*]+$`)
	letterRun = regexp.MustCompile(`[A-Za-zÁÉÍÓÚÑáéíóúñü]{3}`)
)

func isUserText(s string) bool {
	return letterRun.MatchString(s) && !idLike.MatchString(s)
}

// pendingTexts parses the production files of the package and returns, per
// file, what has no English counterpart yet: package-level names that hold
// text and are not bound to an English value, and literals inside function
// bodies that are not an argument of a translating helper.
func pendingTexts(t *testing.T) map[string][]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, fn := range files {
		if strings.HasSuffix(fn, "_test.go") || strings.HasSuffix(fn, "_en.go") || fn == "lang.go" {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, fn, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				if d.Tok != token.VAR && d.Tok != token.CONST {
					continue
				}
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					name := vs.Names[0].Name
					if _, ok := notUserText[name]; ok {
						continue
					}
					bearing := false
					for _, v := range vs.Values {
						walkLiterals(v, false, func(lit string, inFunc bool) {
							if inFunc {
								if _, ok := notUserLiterals[lit]; !ok && isUserText(lit) {
									out[fn] = append(out[fn], fmt.Sprintf("%s: literal %q", fn, lit))
								}
								return
							}
							if isUserText(lit) {
								bearing = true
							}
						})
					}
					if bearing && !bound(name) {
						out[fn] = append(out[fn], fmt.Sprintf("%s: %s", fn, name))
					}
				}
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				walkLiterals(d.Body, true, func(lit string, _ bool) {
					if _, ok := notUserLiterals[lit]; ok || !isUserText(lit) {
						return
					}
					out[fn] = append(out[fn], fmt.Sprintf("%s: literal %q", fn, lit))
				})
			}
		}
	}
	return out
}

// walkLiterals calls visit for each string literal under n that is not an
// argument of a translating helper. inFunc tells whether the literal is
// inside a function body (decided when called from a function, or when the
// walk enters a function literal).
func walkLiterals(n ast.Node, inFunc bool, visit func(lit string, inFunc bool)) {
	var walk func(n ast.Node, inFunc bool)
	walk = func(n ast.Node, inFunc bool) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				walk(x.Body, true)
				return false
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && helpers[id.Name] {
					return false
				}
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					s, err := strconv.Unquote(x.Value)
					if err == nil {
						visit(s, inFunc)
					}
				}
			}
			return true
		})
	}
	walk(n, inFunc)
}

func TestEnglishCatalogPending(t *testing.T) {
	pending := pendingTexts(t)
	var files []string
	total := 0
	for f, items := range pending {
		files = append(files, f)
		total += len(items)
	}
	sort.Strings(files)
	for _, f := range files {
		t.Logf("pending %-24s %4d", f, len(pending[f]))
	}
	t.Logf("pending English texts in total: %d", total)
	if total > 0 && requireCompleteEnglish {
		for _, f := range files {
			for _, item := range pending[f] {
				t.Errorf("no English text: %s", item)
			}
		}
	}
}

func TestTranslatedFilesHaveNoPendingTexts(t *testing.T) {
	pending := pendingTexts(t)
	for _, f := range translatedFiles {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("translated file %s: %v", f, err)
		}
		for _, item := range pending[f] {
			t.Errorf("%s is listed as translated but has no English text: %s", f, item)
		}
	}
}

// Every English value must come with the Spanish one it replaces: an empty
// English text, or a map key the English side lacks, counts as missing.
func TestBindingsHaveAnEnglishText(t *testing.T) {
	for _, gap := range bindingGaps() {
		t.Errorf("no English text for %s", gap)
	}
}

// A translated text must differ from the Spanish one. A text that really is
// the same in both languages is not bound: it has no Spanish words to
// translate and the pending check ignores it.
func TestBoundTextsDifferFromSpanish(t *testing.T) {
	for _, name := range identicalBindings() {
		t.Errorf("binding %s is the same in both languages: it is not a translation", name)
	}
}
