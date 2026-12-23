package text

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
)

// Every status and reason of a row of another machine's lock has its own
// words, in both languages, and no raw code reaches the user.
func TestLockRowStateHasWordsForEveryValue(t *testing.T) {
	rows := []app.LockRow{
		{Status: app.LockInstallable}, {Status: app.LockWeb}, {Status: app.LockAlreadyInstalled},
		{Status: app.LockDisabled, Reason: "disabled"}, {Status: app.LockMissingFolder, Reason: "missing_folder"},
		{Status: app.LockPinnedRef, Reason: "pinned_ref", Ref: "v2"},
	}
	for _, r := range []string{"different_origin", "manual_folder", "unreadable_parked"} {
		rows = append(rows, app.LockRow{Status: app.LockConflict, Reason: app.LockReason(r)})
	}
	for _, r := range []string{"invalid_key", "reserved_key", "renamed", "local", "git", "source_type", "incomplete", "web_invalid_url", "web_host_mismatch"} {
		rows = append(rows, app.LockRow{Status: app.LockUnsupported, Reason: app.LockReason(r)})
	}
	for _, lang := range []string{"es", "en"} {
		UseLanguage(lang)
		t.Cleanup(func() { UseLanguage("es") })
		seen := map[string]app.LockRow{}
		for _, r := range rows {
			got := LockRowState(r)
			if r.Reason != "" && strings.Contains(string(r.Reason), "_") && strings.Contains(got, string(r.Reason)) {
				t.Errorf("%s %s/%s shows the code: %q", lang, r.Status, r.Reason, got)
			}
			if other, ok := seen[got]; ok {
				t.Errorf("%s: %s/%s and %s/%s share %q", lang, r.Status, r.Reason, other.Status, other.Reason, got)
			}
			seen[got] = r
			if w := ansi.StringWidth(got); w > 73 {
				t.Errorf("%s: %q is %d columns wide", lang, got, w)
			}
		}
	}
}

// Every refusal of a lock install is explained in the CLI and in the TUI, in
// both languages; the TUI names no command or flag.
func TestLockRefusalsAreExplained(t *testing.T) {
	refusal := func(kind error) error { return &app.RefusalError{Kind: kind, Err: kind} }
	errs := map[string]error{
		"not regular": refusal(app.ErrForeignLockNotRegular), "too large": refusal(app.ErrForeignLockTooLarge),
		"version": refusal(app.ErrForeignLockVersion), "too many": refusal(app.ErrForeignLockTooManyEntries),
		"duplicate": refusal(app.ErrForeignLockDuplicateKey), "malformed": refusal(app.ErrForeignLockMalformed),
		"not found": &app.RefusalError{Kind: app.ErrLockRowNotFound, Err: fmt.Errorf("%w: %q", app.ErrLockRowNotFound, "a\x1bb")},
		"not installable": &app.RefusalError{Kind: app.ErrLockRowNotInstallable,
			Err: &app.LockSelectionError{Row: app.LockRow{Key: "k", Status: app.LockDisabled}}},
		"batch too large": refusal(app.ErrLockBatchTooLarge), "no commit": refusal(app.ErrNoRecordedCommit),
		"nothing": refusal(app.ErrLockNothingPrepared),
		"stale":   &app.RefusalError{Kind: app.ErrStagingChanged, Err: app.ErrLockBatchStale},
		"big":     refusal(app.ErrSkillTooLarge), "files": refusal(app.ErrSkillUnsupportedFiles),
	}
	for _, lang := range []string{"es", "en"} {
		UseLanguage(lang)
		t.Cleanup(func() { UseLanguage("es") })
		for name, err := range errs {
			for _, f := range []func(error, app.Request) (string, bool){Refusal, TUIRefusal} {
				msg, ok := f(err, app.Request{})
				if !ok || msg == "" || strings.ContainsRune(msg, '\x1b') || (lang == "es" && strings.Contains(msg, err.Error())) {
					t.Errorf("%s %s: %q, %v", lang, name, msg, ok)
				}
			}
			if msg, _ := TUIRefusal(err, app.Request{}); strings.Contains(msg, "--") {
				t.Errorf("%s %s: the TUI names a flag: %q", lang, name, msg)
			}
		}
	}
}

// The TUI asks and reports a batch by how many skills and which.
func TestTUIBatchSummaryNamesTheSkills(t *testing.T) {
	p := app.Proposal{Request: app.Request{Action: app.ActionInstallBatch},
		Batch: &app.LockInstallPreview{Skills: []app.InstallPreview{{Key: "a"}, {Key: "b"}}}}
	name := func(id string) string { return id }
	s := TUIPlanSummary(p, name)
	all := s.Question + strings.Join(s.Lines, " ")
	done := TUIDone(app.Result{Proposal: p}, name)
	for _, got := range []string{all, done} {
		if !strings.Contains(got, "2 skills") || !strings.Contains(got, "a, b") || strings.Contains(got, "install-batch") {
			t.Errorf("batch text = %q", got)
		}
	}
	undo := app.Proposal{Request: app.Request{Action: app.ActionUndo}, Undo: &app.UndoPreview{Of: "install", Snapshot: "s1"},
		Steps: []app.Step{{Kind: "lockRemove", Name: "b"}, {Kind: "lockRemoveLast", Name: "a"}}}
	s = TUIPlanSummary(undo, name)
	if !strings.Contains(strings.Join(s.Lines, " "), "2 skills: a, b") || !strings.Contains(Title(undo), "2 skills: a, b") {
		t.Errorf("undo summary = %+v, title %q", s, Title(undo))
	}
}
