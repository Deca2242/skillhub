package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// Installing the skills of another machine's global lock (docs/design-v4.md
// section 3). The source field of Instalar takes the lock's path: a
// classified list, then the review of the prepared copies, the agents and
// the plan confirmation every install uses, so one approval installs the
// batch and z undoes it whole. A prepared batch lives only while one of
// these screens shows it: leaving any other way discards it.

// lockFlow is the state of the install of another lock.
type lockFlow struct {
	path     string
	rows     []app.LockRow
	marked   map[string]bool
	list     listCursor
	recorded bool

	// batch is what is staged now; Token is "" when nothing is.
	batch app.LockBatch
	// items are the prepared and left out skills, by name.
	items  []lockItem
	review listCursor
	// detailTop and contentTop scroll the focused skill's detail and content.
	detailTop  int
	contentTop int
	targets    []string
	readers    []string
	// jobs are the preparations that have not reported back: quitting waits
	// for them, so that none leaves a copy staged.
	jobs []*lockJob
	// preparing is set while the spinner waits for a preparation.
	preparing bool
}

// lockItem is a skill of the batch: prepared, or left out with its reason.
type lockItem struct {
	key      string
	prepared *app.LockPrepared
	failed   app.LockFailure
	row      app.LockRow
	caps     []app.SkillProfile
	capsErr  error
	content  string
}

// lockJob is a preparation in flight, shared with its goroutine.
type lockJob struct {
	mu                 sync.Mutex
	started, abandoned bool
	done               chan struct{}
	batch              app.LockBatch
}

// begin reports whether the preparation may run: not once the program quits.
func (j *lockJob) begin() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.started = !j.abandoned
	return j.started
}

// lockQuitWait bounds how long quitting waits for a canceled preparation.
const lockQuitWait = 15 * time.Second

// abandon stops a preparation that has not started, waits for one that has,
// and removes what it staged.
func (j *lockJob) abandon(a *app.App) {
	j.mu.Lock()
	j.abandoned = true
	started := j.started
	j.mu.Unlock()
	if !started {
		return
	}
	select {
	case <-j.done:
		// A failure here is only left for recover: the program is closing.
		_ = a.DiscardLockBatch(j.batch)
	case <-time.After(lockQuitWait):
	}
}

type lockReadMsg struct {
	id      int
	reading app.LockReading
	err     error
}

type lockPreparedMsg struct {
	id      int
	job     *lockJob
	batch   app.LockBatch
	items   []lockItem
	targets []string
	readers []string
	err     error
}

// isLockPath tells a lock file from a source: only what starts as a path, so
// owner/repo, a URL or a search stay what they were.
func isLockPath(s string) bool {
	for _, p := range []string{"/", "~/", "./", "../"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// startLockRead reads and classifies the other lock.
func (m *Model) startLockRead(path string) tea.Cmd {
	m.dropLockBatch()
	m.lock = lockFlow{path: path, jobs: m.lock.jobs}
	m.cancelResolve()
	m.busy = true
	m.setStatus(statusInfo, text.TUILockReading())
	id := m.ask()
	ctx, cancel := context.WithCancel(context.Background())
	m.resolveCancel = cancel
	a := m.app
	return func() tea.Msg {
		reading, err := a.ReadLockInstall(ctx, path)
		return lockReadMsg{id: id, reading: reading, err: err}
	}
}

func (m *Model) handleLockRead(msg lockReadMsg) {
	if msg.id == m.v2.asked.id {
		m.cancelResolve()
		m.busy = false
	}
	if errors.Is(msg.err, context.Canceled) {
		return
	}
	if !m.fresh(msg.id) {
		m.dropStale()
		return
	}
	if msg.err != nil {
		why, ok := text.LockReadProblem(m.lock.path, msg.err)
		if ok {
			why = sentence(why)
		} else {
			why = explainManage(msg.err, app.Request{Action: app.ActionInstallBatch})
		}
		m.setStatus(statusError, why)
		return
	}
	m.clearStatus()
	m.lock.rows = msg.reading.Rows
	m.lock.marked = map[string]bool{}
	n := 0
	for _, r := range m.lock.rows {
		if !r.Preselect {
			continue
		}
		if n == app.MaxLockBatch {
			m.setStatus(statusWarn, text.TUILockPreselected())
			break
		}
		m.lock.marked[r.Key] = true
		n++
	}
	m.lock.list = newListCursor()
	m.lock.list.SetLen(len(m.lock.rows))
	m.mode = modeLockList
}

// lockChosen are the marked keys, in the lock's order.
func (m *Model) lockChosen() []string {
	var keys []string
	for _, r := range m.lock.rows {
		if m.lock.marked[r.Key] {
			keys = append(keys, r.Key)
		}
	}
	return keys
}

func (m *Model) handleLockListKey(k string) (tea.Model, tea.Cmd) {
	m.lock.list.SetHeight(m.lockListHeight())
	if m.lock.list.HandleKey(k) {
		m.clearStatus()
		return m, nil
	}
	switch k {
	case "k":
		m.lock.list.HandleKey("up")
	case "j":
		m.lock.list.HandleKey("down")
	case "space", " ":
		m.markLockRow()
	case "v":
		m.lock.recorded = !m.lock.recorded
		m.clearStatus()
		if m.lock.recorded {
			m.setStatus(statusWarn, text.LockRecordedNotice())
		}
	case "esc":
		m.mode = modeNormal
		m.clearStatus()
		m.lock = lockFlow{jobs: m.lock.jobs}
	case "enter":
		if m.busy {
			return m, nil
		}
		keys := m.lockChosen()
		if len(keys) == 0 {
			m.setStatus(statusWarn, text.TUILockNoneMarked())
			return m, nil
		}
		return m, m.startLockPrepare(keys)
	}
	return m, nil
}

// markLockRow marks or unmarks the focused row; only an installable row can
// be marked, and no more than one batch holds.
func (m *Model) markLockRow() {
	i := m.lock.list.Cursor()
	if i >= len(m.lock.rows) {
		return
	}
	r := m.lock.rows[i]
	switch {
	case !r.Installable():
		m.setStatus(statusWarn, text.TUILockState(r, false))
	case m.lock.marked[r.Key]:
		delete(m.lock.marked, r.Key)
		m.clearStatus()
	case len(m.lockChosen()) >= app.MaxLockBatch:
		m.setStatus(statusWarn, text.TUILockFull())
	default:
		m.lock.marked[r.Key] = true
		m.clearStatus()
	}
}

// startLockPrepare prepares the marked rows. As an install, it shows the
// spinner on Instalar, esc cancels it, and it waits for whatever still uses
// the staging.
func (m *Model) startLockPrepare(keys []string) tea.Cmd {
	m.dropLockBatch()
	m.cancelResolve()
	m.busy = true
	m.mode = modeNormal
	m.setStatus(statusInfo, text.TUILockPreparing(len(keys)))
	id := m.ask()
	ctx, cancel := context.WithCancel(context.Background())
	m.resolveCancel = cancel
	job := &lockJob{done: make(chan struct{})}
	m.lock.jobs = append(m.lock.jobs, job)
	m.lock.preparing = true
	run := prepareLockCmd(ctx, m.app, app.LockSelection{Path: m.lock.path, Keys: keys, Recorded: m.lock.recorded}, m.lock.rows, job, id)
	if m.v2.resolving > 0 || m.v2.discarding > 0 {
		m.v2.pendingResolve = &pendingResolve{ctx: ctx, id: id, run: run}
		return nil
	}
	m.v2.resolving++
	return run
}

// prepareLockCmd stages the chosen rows and reads what the review shows. A
// batch whose review cannot be read is discarded at once.
func prepareLockCmd(ctx context.Context, a *app.App, sel app.LockSelection, rows []app.LockRow, job *lockJob, id int) tea.Cmd {
	return func() tea.Msg {
		msg := lockPreparedMsg{id: id, job: job}
		if !job.begin() {
			msg.err = context.Canceled
			return msg
		}
		defer close(job.done)
		batch, err := a.PrepareLockInstall(ctx, sel)
		if err != nil {
			msg.err = err
			return msg
		}
		fail := func(err error) tea.Msg {
			msg.err = errors.Join(err, a.DiscardLockBatch(batch))
			return msg
		}
		rowOf := func(key string) app.LockRow {
			if i := slices.IndexFunc(rows, func(r app.LockRow) bool { return r.Key == key }); i >= 0 {
				return rows[i]
			}
			return app.LockRow{Key: key}
		}
		for _, p := range batch.Prepared {
			diffs, err := a.RevisionDiff(ctx, p.Revision)
			if err != nil {
				return fail(err)
			}
			caps, capsErr := a.RevisionCapabilities(ctx, p.Revision)
			if errors.Is(capsErr, context.Canceled) {
				return fail(capsErr)
			}
			msg.items = append(msg.items, lockItem{key: p.Row.Key, prepared: &p, row: p.Row,
				caps: caps, capsErr: capsErr, content: text.InstallReview(p.Revision, diffs)})
		}
		for _, f := range batch.Failed {
			msg.items = append(msg.items, lockItem{key: f.Key, failed: f, row: rowOf(f.Key)})
		}
		slices.SortFunc(msg.items, func(a, b lockItem) int { return strings.Compare(a.key, b.key) })
		if len(batch.Prepared) > 0 {
			if msg.targets, err = a.ProposeTargets(ctx); err != nil {
				return fail(err)
			}
			ch, err := a.AgentChoices(ctx, "")
			if err != nil {
				return fail(err)
			}
			msg.readers = ch.ReadStore
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		msg.batch, job.batch = batch, batch
		return msg
	}
}

func (m *Model) handleLockPrepared(msg lockPreparedMsg) tea.Cmd {
	m.lock.jobs = slices.DeleteFunc(m.lock.jobs, func(j *lockJob) bool { return j == msg.job })
	if m.v2.resolving > 0 {
		m.v2.resolving--
	}
	if msg.id == m.v2.asked.id {
		m.cancelResolve()
		m.busy = false
		m.lock.preparing = false
	}
	if errors.Is(msg.err, context.Canceled) {
		return m.startPendingResolve()
	}
	if !m.fresh(msg.id) {
		if m.v2.pendingResolve == nil {
			m.dropStale()
		}
		m.discardBatch(msg.batch)
		return m.startPendingResolve()
	}
	if msg.err != nil {
		m.mode = modeLockList
		m.setStatus(statusError, explainManage(msg.err, app.Request{Action: app.ActionInstallBatch}))
		return nil
	}
	m.lock.batch = msg.batch
	m.lock.items = msg.items
	m.lock.targets, m.lock.readers = msg.targets, msg.readers
	m.lock.review = newListCursor()
	m.lock.review.SetLen(len(msg.items))
	m.lock.detailTop, m.lock.contentTop = 0, 0
	m.mode = modeLockReview
	if len(msg.batch.Prepared) == 0 {
		m.setStatus(statusError, sentence(text.TUILockNothingPrepared()))
		return nil
	}
	m.clearStatus()
	return nil
}

// discardBatch removes a batch's staged copies, and says so when it cannot.
func (m *Model) discardBatch(b app.LockBatch) {
	if b.Token == "" {
		return
	}
	if err := m.app.DiscardLockBatch(b); err != nil {
		m.setStatus(statusWarn, strings.TrimSpace(m.status+"\n"+text.TUIDiscardFailed))
	}
}

// dropLockBatch discards what is staged and forgets the review of it.
func (m *Model) dropLockBatch() {
	batch := m.lock.batch
	m.lock.batch, m.lock.items = app.LockBatch{}, nil
	m.discardBatch(batch)
}

// abandonLock leaves nothing staged when the program quits.
func (m *Model) abandonLock() {
	m.dropLockBatch()
	for _, j := range m.lock.jobs {
		j.abandon(m.app)
	}
	m.lock.jobs = nil
}

// backToLockList drops the batch and shows the list again, as it was marked.
func (m *Model) backToLockList() {
	m.dropLockBatch()
	m.mode = modeLockList
}

func (m *Model) focusedLockItem() (lockItem, bool) {
	i := m.lock.review.Cursor()
	if i < 0 || i >= len(m.lock.items) {
		return lockItem{}, false
	}
	return m.lock.items[i], true
}

func (m *Model) handleLockReviewKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "down", "home", "end", "k", "j":
		switch k {
		case "k":
			k = "up"
		case "j":
			k = "down"
		}
		m.lock.review.HandleKey(k)
		m.lock.detailTop, m.lock.contentTop = 0, 0
	case "pgup", "pgdown":
		_, lines, height := m.lockReviewLayout(m.boxWidth())
		m.lock.detailTop = scrolled(m.lock.detailTop, k, len(lines), height)
	case "enter":
		if it, ok := m.focusedLockItem(); ok && it.prepared != nil {
			m.lock.contentTop = 0
			m.mode = modeLockContent
		}
	case "i":
		if len(m.lock.batch.Prepared) == 0 {
			m.setStatus(statusWarn, sentence(text.TUILockNothingPrepared()))
			return m, nil
		}
		m.v2.checks = installChecks(m.lock.targets, m.lock.readers)
		m.clearStatus()
		m.mode = modeLockTargets
	case "esc":
		m.clearStatus()
		m.backToLockList()
	}
	return m, nil
}

// scrolled moves the top line of a window of height over total lines.
func scrolled(top int, k string, total, height int) int {
	switch k {
	case "up", "k":
		top--
	case "down", "j":
		top++
	case "pgup":
		top -= height
	case "pgdown":
		top += height
	case "home":
		top = 0
	case "end":
		top = total
	}
	return max(0, min(top, total-height))
}

func (m *Model) handleLockContentKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "enter", "esc":
		m.mode = modeLockReview
		return m, nil
	}
	lines, height := m.lockContentLayout(m.boxWidth())
	m.lock.contentTop = scrolled(m.lock.contentTop, k, len(lines), height)
	return m, nil
}

func (m *Model) handleLockTargetsKey(k string) (tea.Model, tea.Cmd) {
	if m.v2.checks.moveOrMark(k) {
		return m, nil
	}
	switch k {
	case "enter":
		if m.busy {
			return m, nil
		}
		m.busy = true
		m.mode = modeNormal
		m.setStatus(statusInfo, text.TUIPlanning)
		return m, planLockCmd(m.app, m.lock.batch, m.v2.checks.chosen(), m.ask())
	case "esc":
		m.mode = modeLockReview
	}
	return m, nil
}

func planLockCmd(a *app.App, batch app.LockBatch, targets []string, id int) tea.Cmd {
	return func() tea.Msg {
		p, err := a.PlanLockInstall(context.Background(), batch, targets)
		req := p.Request
		if err != nil {
			req = app.Request{Action: app.ActionInstallBatch}
		}
		return plannedMsg{id: id, req: req, p: p, err: err}
	}
}

// lockRoom is what a box of the flow holds, without its frame.
func (m *Model) lockRoom() int {
	return max(8, m.bodyHeight()-m.styles.box.GetVerticalFrameSize())
}

func (m *Model) lockInner(boxW int) int {
	return max(10, boxW-m.styles.box.GetHorizontalFrameSize())
}

// lockListHead is the heading of the classified list.
func (m *Model) lockListHead(inner int) []string {
	head := []string{m.styles.title.Render(text.TUIInstallStep(1))}
	head = append(head, limitLines(fitLines(strings.TrimSpace(text.LockHeader(m.lock.path, len(m.lock.rows))), inner), inner, 2)...)
	head = append(head, fitLines(text.TUILockMarked(len(m.lockChosen())), inner)...)
	return append(head, fitLines(m.styles.muted.Render(text.TUILockVersion(m.lock.recorded)), inner)...)
}

// lockListDetail explains the focused row whole, however long.
func (m *Model) lockListDetail(inner int) []string {
	i := m.lock.list.Cursor()
	if i >= len(m.lock.rows) {
		return nil
	}
	r := m.lock.rows[i]
	lines := fitLines(text.SafeLine(r.Key)+" · "+text.TUILockOrigin(r), inner)
	lines = append(lines, fitLines(text.TUILockState(r, m.lock.recorded), inner)...)
	return append([]string{""}, limitLines(lines, inner, 4)...)
}

func (m *Model) lockListHeight() int {
	inner := m.lockInner(m.boxWidth())
	// One line is kept for the range of a long list.
	return max(1, m.lockRoom()-len(m.lockListHead(inner))-len(m.lockListDetail(inner))-1)
}

// windowStart keeps cursor on screen in a list of total rows.
func windowStart(cursor, total, height int) int {
	return max(0, min(cursor-height/2, total-height))
}

func (m *Model) renderLockList(boxW int) string {
	inner := m.lockInner(boxW)
	lines := m.lockListHead(inner)
	height := m.lockListHeight()
	start := windowStart(m.lock.list.Cursor(), len(m.lock.rows), height)
	end := min(len(m.lock.rows), start+height)
	width := 0
	for _, r := range m.lock.rows {
		width = max(width, ansi.StringWidth(text.SafeLine(r.Key)))
	}
	width = min(width, 28)
	if len(m.lock.rows) == 0 {
		lines = append(lines, text.TUILockEmpty())
	}
	for i := start; i < end; i++ {
		r := m.lock.rows[i]
		cur, box := "  ", "[ ]"
		if i == m.lock.list.Cursor() {
			cur = "> "
		}
		if m.lock.marked[r.Key] {
			box = "[x]"
		}
		name := ansi.Truncate(text.SafeLine(r.Key), width, "…")
		name += strings.Repeat(" ", max(0, width-ansi.StringWidth(name)))
		origin := ansi.Truncate(text.TUILockOrigin(r), 24, "…")
		line := cur + box + " " + name + "  " + origin + "  " + text.TUILockState(r, m.lock.recorded)
		lines = append(lines, ansi.Truncate(line, inner, "…"))
	}
	if end-start < len(m.lock.rows) {
		lines = append(lines, m.styles.muted.Render(text.TUILockRange(start+1, end, len(m.lock.rows))))
	}
	lines = append(lines, m.lockListDetail(inner)...)
	return m.styles.box.Width(boxW).Render(strings.Join(lines, "\n"))
}

// lockReviewLayout is the review: the heading and the list of skills, then
// the focused one's detail, which scrolls in height lines.
func (m *Model) lockReviewLayout(boxW int) (head, detail []string, height int) {
	inner := m.lockInner(boxW)
	room := m.lockRoom()
	head = []string{m.styles.title.Render(text.TUIInstallStep(2))}
	head = append(head, fitLines(text.TUILockReviewTitle(len(m.lock.batch.Prepared), len(m.lock.batch.Failed), m.lock.batch.Recorded), inner)...)
	rows := max(1, min(len(m.lock.items), (room-len(head))/3))
	start := windowStart(m.lock.review.Cursor(), len(m.lock.items), rows)
	width := 0
	for _, it := range m.lock.items {
		width = max(width, ansi.StringWidth(text.SafeLine(it.key)))
	}
	width = min(width, 30)
	for i := start; i < min(len(m.lock.items), start+rows); i++ {
		it := m.lock.items[i]
		cur, line := "  ", ""
		if i == m.lock.review.Cursor() {
			cur = "> "
		}
		if it.prepared != nil {
			risk, _, hasCaps, _ := lockItemSummary(it)
			line = text.TUILockReviewRow(*it.prepared, width) + text.TUILockReviewMark(risk, hasCaps, it.capsErr != nil)
		} else {
			line = text.TUILockLeftRow(it.failed, it.row, width)
		}
		head = append(head, ansi.Truncate(cur+line, inner, "…"))
	}
	if rows < len(m.lock.items) {
		head = append(head, m.styles.muted.Render(text.TUILockRange(start+1, start+rows, len(m.lock.items))))
	}
	head = append(head, "")
	if it, ok := m.focusedLockItem(); ok {
		if it.prepared != nil {
			detail = fitLines(strings.TrimRight(text.LockReviewSkill(*it.prepared), "\n"), inner)
			if caps := m.formatInstallCapsBlock(it.caps, it.capsErr, true, inner); caps != "" {
				detail = append(detail, strings.Split(caps, "\n")...)
			}
		} else {
			detail = fitLines(text.SafeLine(it.key)+": "+text.TUILockFailure(it.failed, it.row), inner)
		}
	}
	// The last line says where the detail is when it does not fit.
	return head, detail, max(1, room-len(head)-1)
}

func (m *Model) renderLockReview(boxW int) string {
	head, detail, height := m.lockReviewLayout(boxW)
	return m.styles.box.Width(boxW).Render(strings.Join(append(head, m.lockWindow(detail, m.lock.detailTop, height)...), "\n"))
}

// lockWindow is the part of lines on screen, and where it is when cut.
func (m *Model) lockWindow(lines []string, top, height int) []string {
	top = max(0, min(top, len(lines)-height))
	end := min(len(lines), top+height)
	out := slices.Clone(lines[top:end])
	if end-top < len(lines) {
		out = append(out, m.styles.muted.Render(text.TUILockRange(top+1, end, len(lines))))
	}
	return out
}

func (m *Model) lockContentLayout(boxW int) (lines []string, height int) {
	it, ok := m.focusedLockItem()
	if !ok {
		return nil, 1
	}
	content := strings.ReplaceAll(strings.TrimRight(it.content, "\n"), "\t", "    ")
	// The title and the position take a line each.
	return fitLines(content, m.lockInner(boxW)), max(1, m.lockRoom()-2)
}

func (m *Model) renderLockContent(boxW int) string {
	it, _ := m.focusedLockItem()
	lines, height := m.lockContentLayout(boxW)
	title := m.styles.title.Render(ansi.Truncate(text.TUILockContentTitle(it.key), m.lockInner(boxW), "…"))
	return m.styles.box.Width(boxW).Render(strings.Join(append([]string{title}, m.lockWindow(lines, m.lock.contentTop, height)...), "\n"))
}

func (m *Model) renderLockTargets(boxW int) string {
	return m.renderCheckBox(boxW, text.TUIInstallStep(3), "\n"+text.TUIChecksInstall, m.v2.checks)
}

func lockItemSummary(it lockItem) (risk text.Risk, caps []app.Capability, hasCaps, unread bool) {
	if it.prepared != nil {
		risk, _ = text.RiskOf(it.prepared.Revision.Prepared.Labels)
	}
	seen := map[app.Capability]bool{}
	for _, p := range it.caps {
		for _, item := range p.Items {
			if !seen[item.Capability] {
				seen[item.Capability] = true
				caps = append(caps, item.Capability)
			}
		}
		if len(p.Unanalyzed) > 0 {
			unread = true
		}
	}
	hasCaps = len(caps) > 0 || unread
	return risk, caps, hasCaps, unread
}

func (m *Model) lockBatchCapsEntries() []text.LockBatchCapEntry {
	var out []text.LockBatchCapEntry
	for _, it := range m.lock.items {
		if it.prepared == nil {
			continue
		}
		risk, caps, _, unread := lockItemSummary(it)
		out = append(out, text.LockBatchCapEntry{
			Key:     it.key,
			Risk:    risk,
			Caps:    caps,
			Unread:  unread,
			CapsErr: it.capsErr != nil,
		})
	}
	return out
}

func (m *Model) lockBatchCapsBlock(inner int) string {
	lines := text.LockBatchSummaryLines(m.lockBatchCapsEntries())
	if len(lines) == 0 {
		return ""
	}
	return m.styleCapLines(lines, inner)
}

func (m *Model) hasLockBatchSummary() bool {
	return m.v2.plan.Request.Action == app.ActionInstallBatch && len(m.lockBatchCapsEntries()) > 0
}
