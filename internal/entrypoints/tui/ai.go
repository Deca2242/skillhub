package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// The optional AI summary on the Skills tab (docs/design-v3.md section 8): s
// asks for the selected skill, b (batch) for every skill that has no summary for its
// content and language. Nothing runs with the AI off, and before the first
// request the notice says what is sent and where; n or esc cancel it without
// running anything. A batch says how many skills it sends and asks first.

// The keys of the AI summary. Keys are lower case letters (L79: a capital
// does what its lower case does), and these two were free on the Skills tab
// and among the keys every screen takes: b copies a missing skill from the
// globals there (K2). s and n answer elsewhere only inside a confirmation,
// where they mean yes and no; two n in a row open the batch and cancel it.
const (
	keyAISummary    = "s"
	keyAISummaryAll = "n"
)

// aiRequest is what modeAIConfirm asks about: the settings shown, which are
// exactly the ones sent, the skills, and the skill whose summary is redone.
type aiRequest struct {
	cfg    app.AIConfig
	skills []domain.Skill
	batch  bool
	redo   string
}

// startAISummary begins s (batch false) or n (batch true). With the AI off
// the key does nothing visible, like any key the footer does not offer.
func (m *Model) startAISummary(batch bool) (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	cfg, err := m.app.CheckAI()
	if errors.Is(err, app.ErrAIOff) {
		return m, nil
	}
	if err != nil {
		m.setStatus(statusError, aiStatusText("", err))
		return m, nil
	}
	var skills []domain.Skill
	if batch {
		skills = m.app.AIPending(m.skills)
		if len(skills) == 0 {
			m.setStatus(statusInfo, text.TUIAIAllDone())
			return m, nil
		}
	} else {
		row, ok := m.selectedRow()
		if !ok {
			return m, nil // a theme header, or nothing
		}
		if row.Project != nil || row.ParkedKey != "" || row.Missing != nil {
			m.setStatus(statusInfo, text.AIDisabledSkill)
			return m, nil
		}
		sk, ok := m.skillByID(row.ID)
		if !ok {
			m.setStatus(statusInfo, text.AIDisabledSkill)
			return m, nil
		}
		skills = []domain.Skill{sk}
		// Redoing a summary written for other content or in another
		// language asks first (docs/design-v3.md section 8).
		if m.app.AIRedo(sk) {
			m.aiRequest = aiRequest{cfg: cfg, skills: skills, redo: sk.Name}
			m.mode = modeAIConfirm
			return m, nil
		}
		if cfg.Accepted || len(m.app.AIPending(skills)) == 0 {
			return m.runAISummary(aiRequest{cfg: cfg, skills: skills})
		}
	}
	m.aiRequest = aiRequest{cfg: cfg, skills: skills, batch: batch}
	m.mode = modeAIConfirm
	return m, nil
}

func (m *Model) handleAIConfirmKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "s", "y", "enter":
		m.mode = modeNormal
		return m.runAISummary(m.aiRequest)
	case "n", "esc", "q":
		m.mode = modeNormal
		m.aiRequest = aiRequest{}
		m.setStatus(statusInfo, text.TUIAICanceled)
	}
	return m, nil
}

// runAISummary sends req: the notice is accepted first when it was not. esc
// cancels it (cancelAI).
func (m *Model) runAISummary(req aiRequest) (tea.Model, tea.Cmd) {
	m.busy = true
	ctx, cancel := context.WithCancel(context.Background())
	m.aiCancel = cancel
	if req.batch {
		m.setStatus(statusInfo, text.TUIAIBatchRunning(len(req.skills)))
	} else {
		m.setStatus(statusInfo, text.TUIAISummarizing(req.skills[0].Name))
	}
	return m, aiSummaryCmd(ctx, m.app, req)
}

// cancelAI stops a running summary: the request in flight is killed, no
// other one starts, and what was saved stays. The end arrives as an
// aiSummaryMsg. It reports whether one was running.
func (m *Model) cancelAI() bool {
	if m.aiCancel == nil {
		return false
	}
	m.aiCancel()
	m.aiCancel = nil
	return true
}

// aiSummaryMsg is the end of s or b: how many skills were summarized, the
// last summary, and the skill that failed with its error.
type aiSummaryMsg struct {
	batch    bool
	canceled bool
	total    int
	done     int
	name     string
	summary  string
	reused   bool
	err      error
}

// aiSummaryCmd accepts the notice when needed, for the settings shown, and
// asks for each skill in turn; the first failure, or ctx ending, stops, with
// no retry.
func aiSummaryCmd(ctx context.Context, a *app.App, req aiRequest) tea.Cmd {
	return func() tea.Msg {
		msg := aiSummaryMsg{batch: req.batch, total: len(req.skills)}
		if !req.cfg.Accepted {
			if err := a.AcceptAINotice(ctx, req.cfg); err != nil {
				msg.err = err
				return msg
			}
		}
		for _, s := range req.skills {
			if ctx.Err() != nil {
				msg.canceled = true
				return msg
			}
			msg.name = s.Name
			summary, reused, err := a.SummarizeWithAI(ctx, s, req.cfg)
			if err != nil && ctx.Err() != nil {
				msg.canceled = true
				return msg
			}
			if err != nil {
				msg.err = err
				return msg
			}
			msg.done++
			msg.summary, msg.reused = summary, reused
		}
		return msg
	}
}

func (m *Model) handleAISummary(msg aiSummaryMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	m.aiCancel = nil
	m.aiRequest = aiRequest{}
	switch {
	case msg.canceled:
		m.setStatus(statusWarn, text.TUIAIBatchCanceled(msg.done, msg.total))
		if msg.done == 0 {
			return m, nil
		}
	case msg.err != nil:
		status := aiStatusText(msg.name, msg.err)
		if msg.batch {
			status += "\n" + text.AIBatchStopped(msg.done, msg.total)
		}
		m.setStatus(aiStatusKind(msg.err), status)
		if msg.done == 0 {
			return m, nil
		}
	case msg.batch:
		m.setStatus(statusSuccess, text.AIBatchDone(msg.done))
	default:
		m.setStatus(statusSuccess, text.TUIAISummary(msg.name, msg.summary, msg.reused))
		if msg.reused {
			return m, nil
		}
	}
	return m, m.loadData()
}

// aiStatusKind is how loud an error of the AI summary is: the AI being off is
// information, anything else an error.
func aiStatusKind(err error) statusKind {
	if errors.Is(err, app.ErrAIOff) {
		return statusInfo
	}
	return statusError
}

// aiStatusText explains an error of the AI summary; name is the skill it was
// for, or "".
func aiStatusText(name string, err error) string {
	switch {
	case errors.Is(err, app.ErrAIOff):
		return text.TUIAIOff()
	case errors.Is(err, ports.ErrInsightsCorrupt), errors.Is(err, ports.ErrInsightsVersion):
		return text.TUIInsightsRefusal(err)
	}
	reason, status := app.AIReason(err)
	if reason == "" {
		return ExplainError(err)
	}
	if name == "" {
		return text.AIReasonText(reason, status, err)
	}
	return text.AIFailure(name, reason, status, err)
}

// aiKeys are the footer keys of the AI summary, offered only while it is
// configured.
func (m *Model) aiKeys() []string {
	if !m.aiOn {
		return nil
	}
	return []string{text.TUIKeyAISummary, text.TUIKeyAISummaryAll}
}

// aiConfigured reports whether ai_base_url and ai_model are set; it is read
// with the data, so the footer does not read the settings on every frame.
func aiConfigured(a *app.App) bool {
	cfg, err := a.AIConfig()
	return err == nil && cfg.On()
}

// renderAIConfirm is the notice, the size of a batch, or both, with the
// question and its keys.
func (m *Model) renderAIConfirm(boxW int) string {
	req := m.aiRequest
	inner := max(10, boxW-4)
	var b strings.Builder
	question := text.AIBatchQuestion
	if !req.cfg.Accepted {
		b.WriteString(m.styles.title.Render(text.AINoticeTitle()) + "\n")
		for _, l := range text.AINoticeLines(req.cfg.BaseURL, req.cfg.Model) {
			b.WriteString(m.styles.plain.Width(inner).Render(l) + "\n")
		}
		question = text.AINoticeQuestion
	}
	if req.batch {
		b.WriteString(m.styles.plain.Width(inner).Render(text.AIBatchLine(len(req.skills))) + "\n")
	}
	if req.redo != "" {
		b.WriteString(m.styles.plain.Width(inner).Render(text.AIRedoLine(req.redo)) + "\n")
	}
	b.WriteString(m.styles.title.Render(question) + "\n")
	b.WriteString(m.styles.right.Width(inner).Render(m.styles.keys.Render(text.TUIAIConfirmKeys)))
	return m.styles.frame.Width(boxW).Render(b.String())
}
