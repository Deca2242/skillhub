package install_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/manage/toggle"
)

func TestBatchRefusesEmptyTooLargeAndRepeatedKeys(t *testing.T) {
	s := newSite(t, false)
	s.publish("acme/tool", "main", map[string]string{"skills/x/SKILL.md": skillMD("x", "One.")})
	rv := s.review("acme/tool")
	before := s.everything()
	tooMany := make([]install.Review, install.MaxBatch+1)
	for i := range tooMany {
		tooMany[i] = rv
	}
	for _, tt := range []struct {
		name    string
		reviews []install.Review
		want    error
	}{
		{"empty", nil, install.ErrBatchEmpty},
		{"twenty six", tooMany, install.ErrBatchTooLarge},
		{"repeated", []install.Review{rv, rv}, install.ErrBatchCollision},
	} {
		if _, err := s.planner().Batch(tt.reviews, []string{"claude-code"}); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
	sameHome(t, "refused batch", before, s.everything())
}

// A batch of one previews exactly what a single install does; only the plan's
// metadata, and so its identifier, differs.
func TestABatchOfOnePreviewsTheSameAsASingleInstall(t *testing.T) {
	s := newSite(t, false)
	s.publish("acme/tool", "main", map[string]string{"skills/x/SKILL.md": skillMD("x", "One.")})
	rv := s.review("acme/tool")
	single, err := s.planner().Install(rv, []string{"claude-code"})
	must(t, err)
	batch, err := s.planner().Batch([]install.Review{rv}, []string{"claude-code"})
	must(t, err)
	want := single.Preview
	want.PlanID = batch.Plan.ID
	if len(batch.Previews) != 1 || !reflect.DeepEqual(batch.Previews[0], want) {
		t.Errorf("batch preview = %+v, want %+v", batch.Previews, want)
	}
	if !reflect.DeepEqual(batch.Plan.Steps, single.Plan.Steps) {
		t.Errorf("batch steps = %+v, want %+v", batch.Plan.Steps, single.Plan.Steps)
	}
}

func TestResolveGlobalRefusesARefAndAReservedKey(t *testing.T) {
	s := newSite(t, false)
	commit, _ := s.publish("acme/tool", "main", map[string]string{"skills/x/SKILL.md": skillMD("_shared", "One.")})
	l := install.Locked{Key: "x", Source: "acme/tool", SourceType: "github", SkillPath: "skills/x/SKILL.md", Commit: commit}
	if _, err := s.resolver().ResolveGlobal(context.Background(), l); !errors.Is(err, toggle.ErrForeignZone) {
		t.Errorf("reserved: %v", err)
	}
	l.Ref = "v1"
	if _, err := s.resolver().ResolveGlobal(context.Background(), l); !errors.Is(err, install.ErrPinnedRef) {
		t.Errorf("ref: %v", err)
	}
}
