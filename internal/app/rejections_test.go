package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/toggle"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

func TestTheNewRefusalKinds(t *testing.T) {
	for _, tt := range []struct{ cause, kind error }{
		{engine.ErrAgentsLink, app.ErrAgentsLink},
		{toggle.ErrLinkedOutside, app.ErrLinkedOutside},
		{fmt.Errorf("%w: %q", updates.ErrInvalidSnapshotID, "snap\r"), app.ErrDamagedRecord},
	} {
		err := app.RefusalForTest(fmt.Errorf("wrapped: %w", tt.cause))
		var re *app.RefusalError
		if !errors.As(err, &re) || !errors.Is(re.Kind, tt.kind) || !errors.Is(err, tt.cause) {
			t.Errorf("refusal(%v) = %v, want kind %v keeping the cause", tt.cause, err, tt.kind)
			continue
		}
		if tt.kind == app.ErrDamagedRecord && !slices.Equal(re.Related, []string{"snap\r"}) {
			t.Errorf("Related = %q, want the snapshot id", re.Related)
		}
	}
}

// TestRecoverOperationRefusesOnlyTheDamagedRecord: the version 1 recover
// gives the damaged record its own kind, and every other error as the version
// 1 flow returns it, even one a version 2 operation would explain.
func TestRecoverOperationRefusesOnlyTheDamagedRecord(t *testing.T) {
	for _, tt := range []struct {
		name, id string
		refused  bool
		cause    error
	}{
		{"damaged record", "../..", true, updates.ErrInvalidSnapshotID},
		{"a file error a version 2 refusal explains", "gone", false, ports.ErrCrossDevice},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			p := f.home.Paths()
			files := &fakes.FailingFileOps{Inner: fsadapter.NewFileOps(p.Guard())}
			files.Fail = func(c fakes.Call) error {
				if c.Op == "RemoveTree" {
					return ports.ErrCrossDevice
				}
				return nil
			}
			a, err := app.New(app.Deps{
				Paths: p, Files: files, Dirs: fsadapter.NewScanner(p.Guard()), Lock: skillslock.New(p, files),
				State: f.state, Insights: f.state, Settings: f.settings, GitHub: f.gh, Git: f.git,
				Notifier: f.notifier, Background: f.bg, Clock: f.clock,
			})
			if err != nil {
				t.Fatal(err)
			}
			f.record(domain.Operation{ID: "op-1", Kind: domain.OperationApply, Target: "lock:alpha", RestoreSnapshotID: tt.id, StartedAt: t0})

			_, err = a.RecoverOperation(context.Background())

			var re *app.RefusalError
			if !errors.Is(err, tt.cause) || errors.As(err, &re) != tt.refused {
				t.Errorf("RecoverOperation = %v (refusal %t), want %v, refusal %t", err, re != nil, tt.cause, tt.refused)
			}
		})
	}
}
