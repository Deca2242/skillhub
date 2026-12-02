package text

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/app"
)

// Languages the interface can speak. Spanish is the catalog the package is
// written in; English is bound over it by UseLanguage (docs/design-v3.md
// section 9).
const (
	LangES = "es"
	LangEN = "en"
)

// current is the active language. It is set once at start, before the CLI or
// the TUI is built, so it is not guarded: UseLanguage must not run while
// other goroutines read texts.
var current = LangES

// Language returns the active language, "es" or "en".
func Language() string { return current }

// UseLanguage selects the catalog the package serves from now on. Anything
// other than "en" selects Spanish. Call it once at start, before building the
// CLI or the TUI: values read earlier keep the previous language.
func UseLanguage(lang string) {
	english := lang == LangEN
	current = LangES
	if english {
		current = LangEN
	}
	for _, b := range bindings {
		b.apply(english)
	}
	for _, d := range derivations {
		d()
	}
}

// LanguageFrom picks the language to start in. An explicit setting ("es" or
// "en") wins. Without one, the first non-empty value of LC_ALL, LC_MESSAGES
// and LANG, in the order POSIX gives them, decides: a locale of the Spanish
// language ("es", "es_MX.UTF-8") selects Spanish; any other value, or none,
// selects English.
func LanguageFrom(setting string, env func(string) string) string {
	switch s := strings.ToLower(strings.TrimSpace(setting)); s {
	case LangES, LangEN:
		return s
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.ToLower(strings.TrimSpace(env(key)))
		if v == "" {
			continue
		}
		if isSpanishLocale(v) {
			return LangES
		}
		return LangEN
	}
	return LangEN
}

// isSpanishLocale reports whether a lower-case locale name is Spanish:
// "es" alone or followed by a territory, encoding or modifier.
func isSpanishLocale(v string) bool {
	if !strings.HasPrefix(v, LangES) {
		return false
	}
	return len(v) == len(LangES) || strings.ContainsRune("_.@-", rune(v[len(LangES)]))
}

// tr returns the Spanish or the English text, by the active language. It is
// how a function that formats a text chooses its template; the two
// templates must take the same arguments in the same order.
func tr(es, en string) string {
	if current == LangEN {
		return en
	}
	return es
}

// trFixed is a refusal text that does not depend on the request.
func trFixed(es, en string) func(app.Request, []string) string {
	return func(app.Request, []string) string { return tr(es, en) }
}

// trKey is a refusal text whose template takes the key of the request.
func trKey(es, en string) func(app.Request, []string) string {
	return func(req app.Request, _ []string) string { return fmt.Sprintf(tr(es, en), req.Key) }
}

// A binding is a package-level text with its English counterpart. The value
// the package declares is the Spanish one; UseLanguage swaps in the English
// one and back. A text that formats something is not bound: its function
// calls tr.
type binding struct {
	name  string
	apply func(english bool)
	// gaps lists what the English side lacks: an empty text, or the keys of
	// a map it does not translate.
	gaps []string
	// identical is true when the English text equals the Spanish one.
	identical bool
}

var (
	bindings    []binding
	derivations []func()
)

// bind gives the string variable *p, declared in Spanish, its English text.
// name is the identifier, so the tests can tell it was bound.
func bind(name string, p *string, en string) {
	es := *p
	b := binding{name: name, identical: en == es}
	if en == "" {
		b.gaps = []string{name}
	}
	b.apply = func(english bool) {
		if english && en != "" {
			*p = en
		} else {
			*p = es
		}
	}
	bindings = append(bindings, b)
}

// bindDerived declares that *p is computed from other bound texts, so it is
// computed again after every language change. Declare it in the file that
// declares *p; f must work in both languages.
func bindDerived(name string, p *string, f func() string) {
	bindings = append(bindings, binding{name: name, apply: func(bool) {}})
	derivations = append(derivations, func() { *p = f() })
}

// bindMap gives the map m, declared in Spanish, its English values. A key en
// does not have keeps its Spanish value and is reported as a gap.
func bindMap[K comparable, V any](name string, m map[K]V, en map[K]V) {
	es := maps.Clone(m)
	b := binding{name: name}
	for k := range es {
		if _, ok := en[k]; !ok {
			b.gaps = append(b.gaps, fmt.Sprintf("%s[%v]", name, k))
		}
	}
	slices.Sort(b.gaps)
	b.apply = func(english bool) {
		clear(m)
		maps.Copy(m, es)
		if english {
			maps.Copy(m, en)
		}
	}
	bindings = append(bindings, b)
}

// bindSlice gives the slice *s, declared in Spanish, its English elements. en
// must have the same length.
func bindSlice[T any](name string, s *[]T, en []T) {
	es := slices.Clone(*s)
	b := binding{name: name}
	if len(en) != len(es) {
		b.gaps = []string{fmt.Sprintf("%s (%d elements, Spanish has %d)", name, len(en), len(es))}
	}
	b.apply = func(english bool) {
		if english && len(en) == len(es) {
			*s = slices.Clone(en)
		} else {
			*s = slices.Clone(es)
		}
	}
	bindings = append(bindings, b)
}

// bound reports whether a package-level name has an English binding.
func bound(name string) bool {
	return slices.ContainsFunc(bindings, func(b binding) bool { return b.name == name })
}

// boundNames lists every bound name.
func boundNames() []string {
	var out []string
	for _, b := range bindings {
		out = append(out, b.name)
	}
	slices.Sort(out)
	return out
}

// bindingGaps lists what the English side of the bindings lacks.
func bindingGaps() []string {
	var out []string
	for _, b := range bindings {
		out = append(out, b.gaps...)
	}
	slices.Sort(out)
	return out
}

// identicalBindings lists the bound strings whose English text equals the
// Spanish one.
func identicalBindings() []string {
	var out []string
	for _, b := range bindings {
		if b.identical {
			out = append(out, b.name)
		}
	}
	slices.Sort(out)
	return out
}
