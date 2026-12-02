package tui

import (
	"context"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// Copy skills into the project (docs/design-v3.md 6.3): p on the Install tab,
// inside a project. The user types the origin (another project) or presses tab
// for the global skills, sees what it offers by theme, marks skills or whole
// themes and presses enter to see the plan. The plan is confirmed as every
// other (modePlan): nothing is copied until the user approves it.

// keyCopy opens the copy. It was free on the Install tab.
const keyCopy = "p"

// copyState is the copy in progress.
type copyState struct {
	input   textinput.Model
	from    string
	listing app.CopyListing
	rows    []copyRow
	marked  map[string]bool
	cursor  int
}

// copyRow is a theme header or a skill under it.
type copyRow struct {
	header bool
	theme  string
	// members are the skills of a theme row; name and cand are a skill row's.
	members []string
	name    string
	cand    app.CopyCandidate
}

func newCopyInput() textinput.Model {
	input := textinput.New()
	input.CharLimit = 400
	return input
}

// copyListedMsg is what an origin offers, or why it cannot be read.
type copyListedMsg struct {
	id      int
	from    string
	listing app.CopyListing
	err     error
}

// proposalDiscardedMsg is the end of discarding the staged files of a plan.
type proposalDiscardedMsg struct{ err error }

func copyListCmd(a *app.App, raw string, id int) tea.Cmd {
	return func() tea.Msg {
		from, err := a.CopyOrigin(raw)
		if err != nil {
			return copyListedMsg{id: id, err: err}
		}
		listing, err := a.CopyCandidates(context.Background(), from)
		return copyListedMsg{id: id, from: from, listing: listing, err: err}
	}
}

func discardProposalCmd(p app.Proposal) tea.Cmd {
	return func() tea.Msg { return proposalDiscardedMsg{err: p.Discard()} }
}

// openCopy asks for the origin of a copy.
func (m *Model) openCopy() (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	if !m.inProject() {
		m.setStatus(statusInfo, text.TUICopyNotHere)
		return m, nil
	}
	m.askCopyOrigin()
	return m, nil
}

func (m *Model) askCopyOrigin() {
	m.copying.input.Prompt = text.TUICopyOriginPrompt
	m.copying.input.SetValue("")
	m.copying.input.Focus()
	m.clearStatus()
	m.mode = modeCopyOrigin
}

func (m *Model) handleCopyOriginKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.copying.input.Blur()
		m.mode = modeNormal
		m.clearStatus()
		return m, nil
	case "tab":
		return m, m.startCopyList(app.CopyFromGlobal)
	case "enter":
		raw := strings.TrimSpace(m.copying.input.Value())
		if raw == "" {
			return m, nil
		}
		return m, m.startCopyList(raw)
	}
	var cmd tea.Cmd
	m.copying.input, cmd = m.copying.input.Update(msg)
	return m, cmd
}

// startCopyList reads what raw offers in the background.
func (m *Model) startCopyList(raw string) tea.Cmd {
	if m.busy {
		return nil
	}
	m.busy = true
	m.setStatus(statusInfo, text.TUICopyLoading)
	return copyListCmd(m.app, raw, m.ask())
}

func (m *Model) handleCopyListed(msg copyListedMsg) tea.Cmd {
	m.busy = false
	if !m.fresh(msg.id) {
		m.dropStale()
		return nil
	}
	if msg.err != nil {
		m.setStatus(statusError, explainManage(msg.err, app.Request{Action: app.ActionCopy}))
		return nil
	}
	m.clearStatus()
	c := &m.copying
	c.input.Blur()
	c.from, c.listing, c.marked, c.cursor = msg.from, msg.listing, map[string]bool{}, 0
	c.rows = copyRows(msg.listing)
	m.mode = modeCopy
	return nil
}

// copyRows lays the candidates out by theme: the themes with more skills
// first, as the Skills tab does.
func copyRows(l app.CopyListing) []copyRow {
	items := make([]app.ThemeItem, 0, len(l.Candidates))
	by := map[string]app.CopyCandidate{}
	for _, c := range l.Candidates {
		by[c.Name] = c
		items = append(items, app.ThemeItem{Key: c.Name, Name: c.Name, Themes: c.Themes})
	}
	var rows []copyRow
	for _, g := range app.GroupByTheme(items, text.ThemeLabel) {
		head := copyRow{header: true, theme: g.Theme}
		for _, k := range g.Keys {
			if by[k].Selectable() {
				head.members = append(head.members, k)
			}
		}
		rows = append(rows, head)
		for _, k := range g.Keys {
			rows = append(rows, copyRow{theme: g.Theme, name: k, cand: by[k]})
		}
	}
	return rows
}

func (m *Model) handleCopyKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	c := &m.copying
	switch k := msg.String(); k {
	case "up", "k":
		c.cursor = max(0, c.cursor-1)
	case "down", "j":
		c.cursor = min(len(c.rows)-1, c.cursor+1)
	case "home":
		c.cursor = 0
	case "end":
		c.cursor = max(0, len(c.rows)-1)
	case "pgup":
		c.cursor = max(0, c.cursor-10)
	case "pgdown":
		c.cursor = max(0, min(len(c.rows)-1, c.cursor+10))
	case "space", " ":
		c.toggle()
	case "tab":
		// Between a project and the global skills.
		if c.from == app.CopyFromGlobal {
			m.askCopyOrigin()
			return m, nil
		}
		return m, m.startCopyList(app.CopyFromGlobal)
	case "esc", "q":
		m.mode = modeNormal
		m.clearStatus()
	case "enter":
		if m.busy {
			return m, nil
		}
		names := c.chosen()
		if len(names) == 0 {
			m.setStatus(statusWarn, text.TUICopyNeedOne)
			return m, nil
		}
		m.clearStatus()
		m.mode = modeNormal
		return m, m.startPlan(app.Request{Action: app.ActionCopy, Copy: &app.CopyRequest{From: c.from, Names: names}})
	}
	return m, nil
}

// toggle marks, or unmarks, the skill under the cursor, or every skill of the
// theme under it: a theme with something still unmarked marks all, otherwise
// it unmarks all. A skill that is already in the project is never marked.
func (c *copyState) toggle() {
	if c.cursor < 0 || c.cursor >= len(c.rows) {
		return
	}
	r := c.rows[c.cursor]
	if !r.header {
		if r.cand.Selectable() {
			c.marked[r.name] = !c.marked[r.name]
		}
		return
	}
	all := len(r.members) > 0
	for _, n := range r.members {
		all = all && c.marked[n]
	}
	for _, n := range r.members {
		c.marked[n] = !all
	}
}

// chosen are the marked skills, sorted.
func (c *copyState) chosen() []string {
	var out []string
	for n, on := range c.marked {
		if on {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// box is [x], [-] or [ ] for a theme row, and [x], [ ] or [-] (cannot be
// marked) for a skill row.
func (c *copyState) box(r copyRow) string {
	if !r.header {
		switch {
		case !r.cand.Selectable():
			return "[-]"
		case c.marked[r.name]:
			return "[x]"
		}
		return "[ ]"
	}
	n := 0
	for _, k := range r.members {
		if c.marked[k] {
			n++
		}
	}
	switch {
	case len(r.members) == 0:
		return "[-]"
	case n == len(r.members):
		return "[x]"
	case n > 0:
		return "[-]"
	}
	return "[ ]"
}

func (m *Model) renderCopyOrigin(boxW int) string {
	m.copying.input.SetWidth(max(10, boxW-m.styles.box.GetHorizontalFrameSize()-len(text.TUICopyOriginPrompt)-2))
	return m.styles.box.Width(boxW).Render(
		m.styles.title.Render(text.TUICopyTitle(m.app.ProjectDir())) + "\n\n" +
			text.TUICopyOriginHelp + "\n\n" + m.copying.input.View())
}

func (m *Model) renderCopy(boxW int) string {
	c := &m.copying
	rows := make([]string, len(c.rows))
	for i, r := range c.rows {
		cur := "  "
		if i == c.cursor {
			cur = "> "
		}
		if r.header {
			n := 0
			for _, x := range c.rows[i+1:] {
				if x.header {
					break
				}
				n++
			}
			rows[i] = cur + text.TUICopyThemeRow(c.box(r), r.theme, n)
		} else {
			rows[i] = cur + text.TUICopySkillRow(c.box(r), r.cand)
		}
	}
	note := ""
	switch {
	case len(rows) == 0:
		note = text.TUICopyNone
	case len(c.listing.Unread) > 0:
		note = text.TUICopyUnread(c.listing.Unread)
	}
	return m.renderChoiceBox(boxW, m.styles.title.Render(text.TUICopyTitle(m.app.ProjectDir())), text.TUICopyFrom(c.from), note, rows, c.cursor, 0)
}

// withCopyKey adds the key of the copy to the footer of the Install tab, inside
// a project.
func (m *Model) withCopyKey(keys string) string {
	if !m.inProject() {
		return keys
	}
	return keys + " • " + text.TUIKeyCopy
}

// inProject reports whether skillhub was opened inside a project.
func (m *Model) inProject() bool { return m.app != nil && m.app.ProjectDir() != "" }
