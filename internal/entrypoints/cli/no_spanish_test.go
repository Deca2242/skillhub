package cli

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// notUserText lists string literals the guard would take for Spanish but that
// the user never reads as such. Each entry says why. Everything the user
// reads lives in internal/entrypoints/text, so the catalog can switch language.
var notUserText = map[string]string{
	"sí":                  "an answer the confirmation prompt accepts in both languages, not a text shown",
	"required flag(s) \"": "pflag's English error text, matched to translate it (text.CLIFlagErrorPrefixes)",
	"\" not set":          "pflag's English error text, matched to translate it",
	"] are set they must all be set; missing [": "pflag's English error text, matched to translate it",
	"encode JSON: %w": "an internal error of the JSON encoder, in English like every wrapped error",
	"&amp;":           "a markup entity the notification body is escaped with, not a word",
}

var spanishLetters = regexp.MustCompile(`[ÁÉÍÓÚÑáéíóúñü¿¡«»]`)

// spanishWords are the common Spanish words a literal of two or more words
// is checked against.
var spanishWords = map[string]bool{
	"el": true, "la": true, "los": true, "las": true, "del": true, "que": true,
	"para": true, "por": true, "una": true, "con": true, "hay": true,
	"sin": true, "se": true, "de": true, "en": true, "no": true,
	"al": true, "su": true, "tu": true,
}

var (
	// idLike matches what code, not people, writes: identifiers, paths,
	// flags, keys and format verbs in lower case.
	idLike    = regexp.MustCompile(`^[a-z0-9_.:/\-\[\]<>=,|#@+*%\\ ]+$`)
	letterRun = regexp.MustCompile(`[A-Za-zÁÉÍÓÚÑáéíóúñü]{3}`)
)

// looksUserText reports whether a literal may be a text the user reads: it
// has words and is not what code writes (lower-case identifiers and flags),
// or it is lower-case Spanish.
func looksUserText(s string) bool {
	if spanishLetters.MatchString(s) {
		return true
	}
	if !letterRun.MatchString(s) {
		return false
	}
	if !idLike.MatchString(s) {
		return true
	}
	words := strings.Fields(s)
	if len(words) < 2 {
		return false
	}
	for _, w := range words {
		if spanishWords[strings.Trim(w, ".,;:!?()[]\"'`")] {
			return true
		}
	}
	return false
}

// A text for the user is not written here: it is a function or a value of
// internal/entrypoints/text, which serves it in the language chosen at start.
func TestNoSpanishTextOutsideTheTextPackage(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range files {
		if strings.HasSuffix(fn, "_test.go") {
			continue
		}
		fset := gotoken.NewFileSet()
		f, err := parser.ParseFile(fset, fn, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		skip := map[*ast.BasicLit]bool{}
		for _, imp := range f.Imports {
			skip[imp.Path] = true
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if fld, ok := n.(*ast.Field); ok && fld.Tag != nil {
				skip[fld.Tag] = true
			}
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != gotoken.STRING || skip[lit] {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !looksUserText(s) {
				return true
			}
			if _, ok := notUserText[s]; ok {
				return true
			}
			t.Errorf("%s:%d: Spanish text outside internal/entrypoints/text: %q", fn, fset.Position(lit.Pos()).Line, s)
			return true
		})
	}
}
