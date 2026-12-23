package updates_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

func assertSameTree(t *testing.T, got, want map[string]string) {
	t.Helper()
	if maps.Equal(got, want) {
		return
	}
	for k, w := range want {
		if g, ok := got[k]; !ok {
			t.Errorf("%s was removed", k)
		} else if g != w {
			t.Errorf("%s = %.80q, want %.80q", k, g, w)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s was created", k)
		}
	}
}

// damagedIDs are snapshot ids that name no single directory below the
// snapshots one.
var damagedIDs = map[string]string{
	"empty":              "",
	"current dir":        ".",
	"parent dir":         "..",
	"trailing separator": "snap/",
	"absolute":           "/snap",
	"traversal":          "../../../../.agents/skills",
	"nested":             "snap/folder",
	"backslash":          `..\snap`,
	"blank":              " ",
	"nul":                "snap\x00",
}

func TestRecoverRefusesADamagedSnapshotID(t *testing.T) {
	for name, id := range damagedIDs {
		for _, kind := range []domain.OperationKind{domain.OperationApply, domain.OperationUndo} {
			t.Run(fmt.Sprintf("%s/%s", kind, name), func(t *testing.T) {
				f := newFixture(t)
				c, applied, _ := f.applied()
				op := domain.Operation{
					ID: "op-1", Kind: kind, Target: target, CandidateID: c.ID, RestoreSnapshotID: id, StartedAt: t0,
				}
				if err := f.state.RecordOperation(op); err != nil {
					t.Fatal(err)
				}
				before := f.homeTree()
				var touched []string
				f.files.Fail = func(call fakes.Call) error {
					if slices.ContainsFunc(call.Args, func(a string) bool { return strings.HasPrefix(a, f.p.SnapshotsDir()) }) ||
						call.Op == "RemoveTree" {
						touched = append(touched, call.Op+" "+strings.Join(call.Args, " "))
					}
					return nil
				}

				res, err := f.svc.Recover(context.Background())

				if !errors.Is(err, updates.ErrInvalidSnapshotID) {
					t.Errorf("Recover = %v, want ErrInvalidSnapshotID", err)
				} else if !strings.Contains(err.Error(), fmt.Sprintf("%q", id)) {
					t.Errorf("Recover = %q, want it to name the id %q", err, id)
				}
				if want := (updates.RecoverResult{Operation: op}); !reflect.DeepEqual(res, want) {
					t.Errorf("Recover() = %+v, want %+v", res, want)
				}
				if len(touched) != 0 {
					t.Errorf("Recover reached the files before refusing: %q", touched)
				}
				assertSameTree(t, f.homeTree(), before)
				if _, err := os.Stat(filepath.Join(f.p.SnapshotsDir(), applied.SnapshotID, "snapshot.json")); err != nil {
					t.Errorf("the earlier snapshot is gone: %v", err)
				}
			})
		}
	}
}

// The journal is a file too: an undo reads a snapshot from the id it holds.
func TestUndoRefusesADamagedSnapshotIDInTheJournal(t *testing.T) {
	for _, id := range []string{".", "..", "../../../../.agents/skills"} {
		t.Run(id, func(t *testing.T) {
			f := newFixture(t)
			c, _, _ := f.applied()
			err := f.state.AppendJournal(domain.HistoryEntry{
				At: t0, Action: domain.ActionApplied, Target: target, ToSHA: c.ToSHA, SnapshotID: id, Labels: []domain.Label{},
			})
			if err != nil {
				t.Fatal(err)
			}
			before := f.homeTree()
			var read []string
			f.files.Fail = func(call fakes.Call) error {
				if call.Op == "ReadFile" {
					read = append(read, call.Args[0])
				}
				return nil
			}

			_, err = f.svc.Undo(context.Background(), updates.UndoRequest{Target: target, SnapshotID: id})

			if !errors.Is(err, updates.ErrSnapshotNotFound) {
				t.Errorf("Undo = %v, want ErrSnapshotNotFound", err)
			}
			if slices.ContainsFunc(read, func(p string) bool { return filepath.Base(p) == "snapshot.json" }) {
				t.Errorf("Undo read %q", read)
			}
			assertSameTree(t, f.homeTree(), before)
		})
	}
}
