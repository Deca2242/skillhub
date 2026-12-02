package app

import (
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// EnginePlanForTest is the engine plan behind a proposal, for tests that
// play the engine's part directly (a crash after Begin).
func (a *App) EnginePlanForTest(p Proposal) (engine.Plan, error) { return p.plan, nil }

// RefusalForTest is refusal, for tests of the mapping of a planner error
// that the app's own composition cannot produce.
func RefusalForTest(err error) error { return refusal(err) }

// NewScanMemoForTest is newScanMemo.
func NewScanMemoForTest(s ports.SkillDirScanner) ports.SkillDirScanner { return newScanMemo(s) }
