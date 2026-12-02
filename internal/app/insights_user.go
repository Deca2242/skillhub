package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// InsightSourceUser is the origin of themes the user corrected
// (docs/design-v3.md 5.5, R2).
const InsightSourceUser = "user"

var (
	// ErrNoThemes reports a correction with no theme: it is not saved.
	ErrNoThemes = errors.New("a skill needs at least one theme")
	// ErrUnknownTheme reports a theme id that is not in the list of themes.
	ErrUnknownTheme = errors.New("unknown theme")
)

// userInsights reads the corrections of insights.json, once per call. Without
// the port, or when the file is corrupt or of an unknown version, it is empty:
// the view falls back to the rules (InsightsProblem says why).
func (a *App) userInsights() map[string]domain.InsightEntry {
	if a.d.Insights == nil {
		return nil
	}
	f, err := a.d.Insights.LoadInsights()
	if err != nil {
		return nil
	}
	return f.Items
}

// InsightsProblem reports why insights.json cannot be used (corrupt, or of a
// version this one does not know), or nil. The caller informs the user; the
// app keeps working with the rules.
func (a *App) InsightsProblem() error {
	if a.d.Insights == nil {
		return nil
	}
	_, err := a.d.Insights.LoadInsights()
	return err
}

// withCorrection applies the user's correction of s to in: it wins over the
// rules, whatever the rules say now (R2). Unknown theme ids are dropped, and
// with none left the rules stand.
func withCorrection(in SkillInsight, s domain.Skill, user map[string]domain.InsightEntry) SkillInsight {
	e, ok := user[s.ID]
	if !ok || e.ThemesSource != InsightSourceUser {
		return in
	}
	known := ThemeIDs()
	var themes []string
	for _, id := range e.Themes {
		if slices.Contains(known, id) && !slices.Contains(themes, id) {
			themes = append(themes, id)
		}
	}
	if len(themes) == 0 {
		return in
	}
	in.Themes = themes
	in.Source = InsightSourceUser
	in.Stale = e.ContentTreeSHA != contentSHA(s)
	return in
}

// contentSHA identifies the content of s: its distinct, non-empty tree SHAs,
// sorted, so the order of its locations does not matter.
func contentSHA(s domain.Skill) string {
	var shas []string
	for _, l := range s.Locations {
		if l.ContentTreeSHA != "" && !slices.Contains(shas, l.ContentTreeSHA) {
			shas = append(shas, l.ContentTreeSHA)
		}
	}
	slices.Sort(shas)
	return strings.Join(shas, ",")
}

// SetThemes saves the user's correction of the themes of s. It needs at least
// one theme, all of them known, and writes only insights.json under the state
// lock: no skill folder and no lock of skills.
func (a *App) SetThemes(ctx context.Context, s domain.Skill, themes []string) error {
	var clean []string
	for _, id := range themes {
		if !slices.Contains(ThemeIDs(), id) {
			return fmt.Errorf("%w: %s", ErrUnknownTheme, id)
		}
		if !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return ErrNoThemes
	}
	return a.editInsights(ctx, func(items map[string]domain.InsightEntry) {
		e := items[s.ID]
		e.Themes, e.ThemesSource = clean, InsightSourceUser
		e.ContentTreeSHA = contentSHA(s)
		e.UpdatedAt = a.d.Clock.Now().UTC().Format(time.RFC3339)
		items[s.ID] = e
	})
}

// ClearThemes removes the correction of s: its themes come from the rules
// again. What else its entry holds (an AI summary) stays.
func (a *App) ClearThemes(ctx context.Context, s domain.Skill) error {
	return a.editInsights(ctx, func(items map[string]domain.InsightEntry) {
		e, ok := items[s.ID]
		if !ok {
			return
		}
		e.Themes, e.ThemesSource = nil, ""
		if e.Summary == "" {
			delete(items, s.ID)
			return
		}
		items[s.ID] = e
	})
}

// editInsights is a read-modify-write of insights.json under the state lock.
func (a *App) editInsights(ctx context.Context, edit func(map[string]domain.InsightEntry)) error {
	if a.d.Insights == nil {
		return fmt.Errorf("%w: Insights", ErrMissingDependency)
	}
	release, err := a.d.State.Lock(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()
	f, err := a.d.Insights.LoadInsights()
	if err != nil {
		return err
	}
	if f.Items == nil {
		f.Items = map[string]domain.InsightEntry{}
	}
	edit(f.Items)
	return a.d.Insights.SaveInsights(f)
}
