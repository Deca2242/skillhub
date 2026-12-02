package openaicompat

import "testing"

// configLine escapes every character that could end the quoted value or the
// line of curl's config, whatever the caller already checked.
func TestConfigLineEscapesQuotesBackslashesAndLineBreaks(t *testing.T) {
	got := configLine("header", "a\"b\\c\nd\re\tf")
	want := "header = \"a\\\"b\\\\c\\nd\\re\\tf\"\n"
	if got != want {
		t.Errorf("configLine = %q, want %q", got, want)
	}
}

// Keys that differ only in case are duplicates, at every level: encoding/json
// matches struct fields without case.
func TestKeysThatDifferOnlyInCaseAreDuplicates(t *testing.T) {
	for _, doc := range []string{`{"summary":"a","SUMMARY":"b"}`, `{"x":{"role":"a","Role":"b"}}`, `[{"k":1,"K":2}]`} {
		if err := noDuplicateKeys([]byte(doc)); err == nil {
			t.Errorf("noDuplicateKeys(%s) = nil, want a duplicate", doc)
		}
	}
	if err := noDuplicateKeys([]byte(`{"a":{"b":1},"c":{"b":2}}`)); err != nil {
		t.Errorf("the same key in two objects is not a duplicate: %v", err)
	}
}

// encoding/json folds field names with Unicode simple folding (U+017F is s,
// U+212A is k), so a key that is not ASCII could alias a field: it is refused.
func TestKeysThatAreNotASCIIAreRefused(t *testing.T) {
	for _, doc := range []string{
		`{"finish_reason":"length","fini` + "ſ" + `h_reason":"stop"}`,
		`{"choice` + "ſ" + `":[]}`,
		`{"x":{"` + "K" + `ey":1}}`,
	} {
		if err := noDuplicateKeys([]byte(doc)); err == nil {
			t.Errorf("noDuplicateKeys(%s) = nil, want a refusal", doc)
		}
	}
	if err := noDuplicateKeys([]byte(`{"summary":"Ayuda con las pruebas ñ"}`)); err != nil {
		t.Errorf("a value that is not ASCII was refused: %v", err)
	}
}
