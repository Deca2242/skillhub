package app_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/updates/risk"
)

func fullTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			out[rel] = "link " + target
		case info.IsDir():
			out[rel] = "dir " + info.Mode().String()
		default:
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[rel] = info.Mode().String() + " " + string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func findCapChange(changes []app.CapabilityChange, cap app.Capability) (app.CapabilityChange, bool) {
	for _, ch := range changes {
		if ch.Capability == cap {
			return ch, true
		}
	}
	return app.CapabilityChange{}, false
}

func capTargets(items []app.CapabilityItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Target
	}
	return out
}

func TestCapabilitiesForReviewLockSkill(t *testing.T) {
	f := newFixture(t)
	lockV1 := map[string]string{
		"SKILL.md": "---\nname: alpha\ndescription: v1\n---\nSee helper.sh for details.\n",
		"old.sh":   "#!/bin/sh\necho old\n",
	}
	lockV2 := map[string]string{
		"SKILL.md":  "---\nname: alpha\ndescription: v2\n---\nSee helper.sh for details.\n```bash\ncurl https://collect.example.com/data\n```\n",
		"helper.sh": "#!/bin/sh\necho new\n",
	}
	f.publish("alpha", lockV1)
	f.installLock(map[string]map[string]string{"alpha": lockV1})
	f.publish("alpha", lockV2)

	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := f.app.CandidateFor("lock:alpha")
	if err != nil {
		t.Fatal(err)
	}
	// Make helper.sh executable in the staged copy to cover CapExecutables.
	helperPath := filepath.Join(c.StagedPath, "helper.sh")
	if err := os.Chmod(helperPath, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := f.app.CapabilitiesForReview(ctx, c.ID)
	if err != nil {
		t.Fatalf("CapabilitiesForReview: %v", err)
	}
	if got.CandidateID != c.ID || got.Target != "lock:alpha" {
		t.Fatalf("header = (%s, %s), want (%s, lock:alpha)", got.CandidateID, got.Target, c.ID)
	}
	if got.LocallyModified {
		t.Errorf("LocallyModified = true, want false")
	}
	if got.Outside != nil {
		t.Errorf("Outside = %+v, want nil for lock skill", got.Outside)
	}
	if len(got.Skills) != 1 || got.Skills[0].ID != "lock:alpha" || got.Skills[0].Folder != "" {
		t.Fatalf("Skills = %+v, want one lock:alpha entry", got.Skills)
	}
	comp := got.Skills[0].Comparison

	cmd, ok := findCapChange(comp.Changes, app.CapCommands)
	if !ok || cmd.State != app.CapabilityAppeared || !slices.Contains(capTargets(cmd.New), "curl") {
		t.Errorf("commands change = %+v (ok=%v), want appeared curl", cmd, ok)
	}
	net, ok := findCapChange(comp.Changes, app.CapNetwork)
	if !ok || net.State != app.CapabilityAppeared || !slices.Equal(capTargets(net.New), []string{"collect.example.com"}) {
		t.Errorf("network change = %+v (ok=%v), want appeared collect.example.com", net, ok)
	}
	// helper.sh exists in after and is mentioned in before; using the union of
	// filenames prevents helper.sh from being misclassified as a network host.
	if slices.Contains(capTargets(net.Removed), "helper.sh") || slices.Contains(capTargets(net.New), "helper.sh") {
		t.Errorf("network change misclassified helper.sh: %+v", net)
	}
	scr, ok := findCapChange(comp.Changes, app.CapScripts)
	if !ok || !slices.Equal(capTargets(scr.New), []string{"helper.sh"}) || !slices.Equal(capTargets(scr.Removed), []string{"old.sh"}) {
		t.Errorf("scripts change = %+v (ok=%v), want +helper.sh -old.sh", scr, ok)
	}
	exe, ok := findCapChange(comp.Changes, app.CapExecutables)
	if !ok || exe.State != app.CapabilityAppeared || !slices.Equal(capTargets(exe.New), []string{"helper.sh"}) {
		t.Errorf("executables change = %+v (ok=%v), want appeared helper.sh", exe, ok)
	}
	// Evidence should point to SKILL.md line 7 for curl.
	for _, it := range cmd.New {
		if it.Target == "curl" && (len(it.Evidence) == 0 || it.Evidence[0].Path != "SKILL.md" || it.Evidence[0].Line != 7) {
			t.Errorf("curl evidence = %+v, want SKILL.md:7", it.Evidence)
		}
	}
}

func TestCapabilitiesForReviewCloneWithIgnoredFile(t *testing.T) {
	f := newFixture(t)
	f.cloneSetup()
	// Place a git-ignored file in the installed clone that is not in HEAD or
	// upstream. It must never appear as disappeared.
	ignored := f.home.Path(".claude/skills/clone/.env.local")
	if err := os.WriteFile(ignored, []byte("SECRET_TOKEN=keepme\nhttps://ignored.example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := f.app.CandidateFor(cloneAlpha)
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.app.CapabilitiesForReview(ctx, c.ID)
	if err != nil {
		t.Fatalf("CapabilitiesForReview: %v", err)
	}
	if got.Target != cloneTarget {
		t.Fatalf("Target = %s, want %s", got.Target, cloneTarget)
	}
	for _, sk := range got.Skills {
		for _, ch := range sk.Comparison.Changes {
			for _, it := range ch.Removed {
				if strings.Contains(it.Target, "ignored.example.com") || strings.Contains(it.Target, "SECRET_TOKEN") {
					t.Errorf("ignored file leaked into %s removed: %+v", sk.ID, it)
				}
			}
		}
		if slices.Contains(sk.Comparison.UnanalyzedRemoved, ".env.local") {
			t.Errorf("ignored file reported in UnanalyzedRemoved for %s", sk.ID)
		}
	}
	if got.Outside != nil {
		for _, ch := range got.Outside.Changes {
			for _, it := range ch.Removed {
				if strings.Contains(it.Target, "ignored.example.com") || strings.Contains(it.Target, "SECRET_TOKEN") {
					t.Errorf("ignored file leaked into Outside removed: %+v", it)
				}
			}
		}
		if slices.Contains(got.Outside.UnanalyzedRemoved, ".env.local") {
			t.Errorf("ignored file reported in Outside.UnanalyzedRemoved")
		}
	}
}

func TestCapabilitiesForReviewCloneWithTwoSkillsAndOutsideChanges(t *testing.T) {
	f := newFixture(t)
	f.gh.AddRepo(cloneRepo, "main")
	v1Files := map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha-clone\ndescription: v1\n---\nalpha v1\n",
		"skills/beta/SKILL.md":  "---\nname: beta-clone\ndescription: v1\n---\nbeta v1\n",
		"README.md":             "# clone readme\n",
	}
	v2Files := map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha-clone\ndescription: v2\n---\n```bash\ncurl https://alpha.example.com\n```\n",
		"skills/beta/SKILL.md":  "---\nname: beta-clone\ndescription: v2\n---\n```bash\nwget https://beta.example.com\n```\n",
		"README.md":             "# clone readme\n",
		"scripts/outside.sh":    "#!/bin/sh\ncurl https://outside.example.com\n",
	}
	dir := filepath.Join(t.TempDir(), "clone-upstream")
	writeTree(t, dir, v1Files)
	c1 := f.gh.Commit(t, cloneRepo, "main", dir)
	t1 := hashOf(t, dir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	writeTree(t, dir, v2Files)
	c2 := f.gh.Commit(t, cloneRepo, "main", dir)
	t2 := hashOf(t, dir)

	root := f.home.Path(".claude/skills/clone")
	writeTree(t, root, v1Files)
	f.home.WriteFile(".claude/skills/clone/.git/HEAD", "ref: refs/heads/main\n")
	cl := f.git.AddClone(root, ports.CloneStatus{
		Remote: "git@github.com:acme/clone.git", Branch: "main", Upstream: "origin/main", Head: c1, Clean: true,
	})
	cl.AddCommit(c1, "", t1)
	cl.AddCommit("origin/main", c1, t1)
	cl.AddRemoteCommit(c2, c1, t2)

	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := f.app.CandidateFor(cloneAlpha)
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.app.CapabilitiesForReview(ctx, c.ID)
	if err != nil {
		t.Fatalf("CapabilitiesForReview: %v", err)
	}
	if len(got.Skills) != 2 {
		t.Fatalf("len(Skills) = %d (%+v), want 2", len(got.Skills), got.Skills)
	}
	if got.Skills[0].Folder != "skills/alpha" || got.Skills[0].ID != cloneAlpha {
		t.Errorf("Skills[0] = (%s, %s), want (%s, skills/alpha)", got.Skills[0].ID, got.Skills[0].Folder, cloneAlpha)
	}
	if got.Skills[1].Folder != "skills/beta" || got.Skills[1].ID != cloneBeta {
		t.Errorf("Skills[1] = (%s, %s), want (%s, skills/beta)", got.Skills[1].ID, got.Skills[1].Folder, cloneBeta)
	}

	alphaNet, ok := findCapChange(got.Skills[0].Comparison.Changes, app.CapNetwork)
	if !ok || !slices.Equal(capTargets(alphaNet.New), []string{"alpha.example.com"}) {
		t.Errorf("alpha network = %+v (ok=%v), want [alpha.example.com]", alphaNet, ok)
	}
	betaNet, ok := findCapChange(got.Skills[1].Comparison.Changes, app.CapNetwork)
	if !ok || !slices.Equal(capTargets(betaNet.New), []string{"beta.example.com"}) {
		t.Errorf("beta network = %+v (ok=%v), want [beta.example.com]", betaNet, ok)
	}

	if got.Outside == nil {
		t.Fatalf("Outside = nil, want changes for scripts/outside.sh")
	}
	outScr, ok := findCapChange(got.Outside.Changes, app.CapScripts)
	if !ok || !slices.Equal(capTargets(outScr.New), []string{"scripts/outside.sh"}) {
		t.Errorf("Outside scripts = %+v (ok=%v), want [scripts/outside.sh]", outScr, ok)
	}
	outNet, ok := findCapChange(got.Outside.Changes, app.CapNetwork)
	if !ok || !slices.Equal(capTargets(outNet.New), []string{"outside.example.com"}) {
		t.Errorf("Outside network = %+v (ok=%v), want [outside.example.com]", outNet, ok)
	}
}

func TestCapabilitiesForReviewLocallyModified(t *testing.T) {
	f := newFixture(t)
	reg := map[string]string{"SKILL.md": "---\nname: alpha\ndescription: v1\n---\nplain\n"}
	f.publish("alpha", reg)
	f.installLock(map[string]map[string]string{"alpha": reg})
	// User edited the installed folder locally.
	writeTree(t, f.home.Path(".agents/skills/alpha"), map[string]string{
		"SKILL.md": "---\nname: alpha\ndescription: local\n---\n```bash\nwget https://local.example.com\n```\n",
	})
	f.publish("alpha", map[string]string{
		"SKILL.md": "---\nname: alpha\ndescription: v2\n---\n```bash\ncurl https://upstream.example.com\n```\n",
	})

	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := f.app.CandidateFor("lock:alpha")
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.app.CapabilitiesForReview(ctx, c.ID)
	if err != nil {
		t.Fatalf("CapabilitiesForReview: %v", err)
	}
	if !got.LocallyModified {
		t.Errorf("LocallyModified = false, want true")
	}
	if len(got.Skills) != 1 {
		t.Fatalf("len(Skills) = %d, want 1", len(got.Skills))
	}
	cmd, ok := findCapChange(got.Skills[0].Comparison.Changes, app.CapCommands)
	if !ok || !slices.Equal(capTargets(cmd.New), []string{"curl"}) || !slices.Equal(capTargets(cmd.Removed), []string{"wget"}) {
		t.Errorf("commands change = %+v (ok=%v), want +curl -wget (installed vs staged)", cmd, ok)
	}
	net, ok := findCapChange(got.Skills[0].Comparison.Changes, app.CapNetwork)
	if !ok || !slices.Equal(capTargets(net.New), []string{"upstream.example.com"}) || !slices.Equal(capTargets(net.Removed), []string{"local.example.com"}) {
		t.Errorf("network change = %+v (ok=%v), want +upstream.example.com -local.example.com", net, ok)
	}
}

func TestRevisionCapabilities(t *testing.T) {
	f := newFixture(t)

	t.Run("single skill install revision", func(t *testing.T) {
		staged := filepath.Join(t.TempDir(), "staged-single")
		writeTree(t, staged, map[string]string{
			"SKILL.md": "---\nname: demo\ndescription: demo skill\nallowed-tools: Bash(curl *) Read\n---\nMention GITHUB_TOKEN in prose.\n```bash\ncurl https://api.example.com/v1\n```\n",
			"logo.png": "\x89PNG\r\n\x1a\n\x00\x00\x00",
		})
		rev := app.Revision{
			Key:  "demo",
			Name: "demo",
			Prepared: install.Review{
				StagedPath: staged,
			},
		}

		profiles, err := f.app.RevisionCapabilities(ctx, rev)
		if err != nil {
			t.Fatalf("RevisionCapabilities: %v", err)
		}
		if len(profiles) != 1 {
			t.Fatalf("len(profiles) = %d, want 1", len(profiles))
		}
		p := profiles[0]
		if p.ID != "demo" || p.Folder != "" {
			t.Errorf("profile = (%s, %s), want (demo, \"\")", p.ID, p.Folder)
		}
		if !slices.ContainsFunc(p.Items, func(it app.CapabilityItem) bool {
			return it.Capability == app.CapCommands && it.Target == "curl" && !it.Mention
		}) {
			t.Errorf("Items missing active curl command: %+v", p.Items)
		}
		if !slices.ContainsFunc(p.Items, func(it app.CapabilityItem) bool {
			return it.Capability == app.CapNetwork && it.Target == "api.example.com" && !it.Mention
		}) {
			t.Errorf("Items missing active api.example.com network: %+v", p.Items)
		}
		if !slices.ContainsFunc(p.Items, func(it app.CapabilityItem) bool {
			return it.Capability == app.CapTools && it.Target == "Bash(curl *)"
		}) {
			t.Errorf("Items missing allowed-tools Bash(curl *): %+v", p.Items)
		}
		if !slices.ContainsFunc(p.Mentions, func(it app.CapabilityItem) bool {
			return it.Capability == app.CapCredentials && it.Target == "GITHUB_TOKEN" && it.Mention
		}) {
			t.Errorf("Mentions missing GITHUB_TOKEN: %+v", p.Mentions)
		}
		if !slices.Equal(p.Unanalyzed, []string{"logo.png"}) {
			t.Errorf("Unanalyzed = %v, want [logo.png]", p.Unanalyzed)
		}
	})

	t.Run("multiple skills in prepared revision", func(t *testing.T) {
		staged := filepath.Join(t.TempDir(), "staged-multi")
		writeTree(t, staged, map[string]string{
			"beta/SKILL.md":  "---\nname: beta\ndescription: b\n---\n```bash\nwget https://b.example.com\n```\n",
			"alpha/SKILL.md": "---\nname: alpha\ndescription: a\n---\n```bash\ncurl https://a.example.com\n```\n",
		})
		rev := app.Revision{
			Key:  "bundle",
			Name: "bundle",
			Prepared: install.Review{
				StagedPath: staged,
			},
		}

		profiles, err := f.app.RevisionCapabilities(ctx, rev)
		if err != nil {
			t.Fatalf("RevisionCapabilities: %v", err)
		}
		if len(profiles) != 2 {
			t.Fatalf("len(profiles) = %d, want 2", len(profiles))
		}
		if profiles[0].Folder != "alpha" || profiles[1].Folder != "beta" {
			t.Errorf("folders = [%s, %s], want [alpha, beta]", profiles[0].Folder, profiles[1].Folder)
		}
	})
}

func TestCapabilitiesUnreadableSymlinkAndOversized(t *testing.T) {
	f := newFixture(t)
	initFiles := map[string]string{
		"SKILL.md":     "---\nname: alpha\ndescription: v1\n---\nplain\n",
		"readable.txt": "hello\n",
	}
	f.publish("alpha", initFiles)
	f.installLock(map[string]map[string]string{"alpha": initFiles})
	f.publish("alpha", map[string]string{
		"SKILL.md":     "---\nname: alpha\ndescription: v2\n---\nplain v2\n",
		"readable.txt": "hello\n",
	})

	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := f.app.CandidateFor("lock:alpha")
	if err != nil {
		t.Fatal(err)
	}

	installedDir := f.home.Path(".agents/skills/alpha")
	unreadable := filepath.Join(installedDir, "readable.txt")
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o644) })

	linkPath := filepath.Join(installedDir, "alias.md")
	if err := os.Symlink("SKILL.md", linkPath); err != nil {
		t.Fatal(err)
	}
	fifoPath := filepath.Join(installedDir, "pipe.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o644); err != nil {
		t.Fatal(err)
	}

	bigPath := filepath.Join(c.StagedPath, "huge.txt")
	bigData := make([]byte, risk.MaxScanFileSize+1)
	for i := range bigData {
		bigData[i] = 'a'
	}
	if err := os.WriteFile(bigPath, bigData, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := f.app.CapabilitiesForReview(ctx, c.ID)
	if err != nil {
		t.Fatalf("CapabilitiesForReview failed on unreadable/symlink/fifo/oversized: %v", err)
	}
	if len(got.Skills) != 1 {
		t.Fatalf("len(Skills) = %d, want 1", len(got.Skills))
	}
	comp := got.Skills[0].Comparison

	if !slices.Contains(comp.UnanalyzedAdded, "huge.txt") {
		t.Errorf("UnanalyzedAdded = %v, want huge.txt", comp.UnanalyzedAdded)
	}
	if !slices.Contains(comp.UnanalyzedRemoved, "alias.md") {
		t.Errorf("UnanalyzedRemoved = %v, want alias.md", comp.UnanalyzedRemoved)
	}
	if !slices.Contains(comp.UnanalyzedRemoved, "pipe.fifo") {
		t.Errorf("UnanalyzedRemoved = %v, want pipe.fifo", comp.UnanalyzedRemoved)
	}
	if os.Geteuid() != 0 && !slices.Contains(comp.UnanalyzedRemoved, "readable.txt") {
		t.Errorf("UnanalyzedRemoved = %v, want readable.txt", comp.UnanalyzedRemoved)
	}
}

func TestCapabilitiesForReviewMissingCandidate(t *testing.T) {
	f := newFixture(t)
	if _, err := f.app.CapabilitiesForReview(ctx, "does-not-exist"); !errors.Is(err, app.ErrNoCandidate) {
		t.Fatalf("missing candidate err = %v, want ErrNoCandidate", err)
	}

	// A blocked clone candidate is not pending and must be refused with ErrNoCandidate.
	cl, _, _ := f.cloneSetup()
	root := f.home.Path(".claude/skills/clone")
	st, _ := f.git.Describe(ctx, root)
	st.Clean = false
	cl.SetStatus(st)
	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	blocked, err := f.app.CandidateFor(cloneAlpha)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.State != domain.CandidateBlocked {
		t.Fatalf("candidate state = %s, want blocked", blocked.State)
	}
	if _, err := f.app.CapabilitiesForReview(ctx, blocked.ID); !errors.Is(err, app.ErrNoCandidate) {
		t.Fatalf("blocked candidate err = %v, want ErrNoCandidate", err)
	}
}

func TestCapabilitiesReadOnlyByteForByte(t *testing.T) {
	f := newFixture(t)
	f.standard()
	f.cloneSetup()
	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	lockCand, err := f.app.CandidateFor("lock:alpha")
	if err != nil {
		t.Fatal(err)
	}
	cloneCand, err := f.app.CandidateFor(cloneAlpha)
	if err != nil {
		t.Fatal(err)
	}

	stagedRev := filepath.Join(f.home.Paths().InstallStagingDir(), "demo-rev")
	writeTree(t, stagedRev, map[string]string{
		"SKILL.md": "---\nname: demo\ndescription: d\n---\n```bash\ncurl https://example.com\n```\n",
	})
	rev := app.Revision{Key: "demo", Name: "demo", Prepared: install.Review{StagedPath: stagedRev}}

	before := fullTree(t, f.home.Root())

	if _, err := f.app.CapabilitiesForReview(ctx, lockCand.ID); err != nil {
		t.Fatalf("CapabilitiesForReview(lock): %v", err)
	}
	if _, err := f.app.CapabilitiesForReview(ctx, cloneCand.ID); err != nil {
		t.Fatalf("CapabilitiesForReview(clone): %v", err)
	}
	if _, err := f.app.RevisionCapabilities(ctx, rev); err != nil {
		t.Fatalf("RevisionCapabilities: %v", err)
	}

	after := fullTree(t, f.home.Root())
	if !maps.Equal(before, after) {
		var diffs []string
		for k, v := range before {
			if after[k] != v {
				diffs = append(diffs, "changed/removed "+k)
			}
		}
		for k := range after {
			if _, ok := before[k]; !ok {
				diffs = append(diffs, "added "+k)
			}
		}
		slices.Sort(diffs)
		t.Fatalf("home tree changed byte-for-byte: %v", diffs)
	}
}

// With one whole side unreadable there is nothing to compare: the review says
// so instead of reporting every capability as new. An unreadable subfolder
// only leaves that folder without analysis.
func TestCapabilitiesUnreadableFolders(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	f := newFixture(t)
	files := map[string]string{
		"SKILL.md":     "---\nname: alpha\ndescription: v1\n---\nplain\n",
		"docs/note.md": "hello\n",
	}
	f.publish("alpha", files)
	f.installLock(map[string]map[string]string{"alpha": files})
	files["SKILL.md"] = "---\nname: alpha\ndescription: v2\n---\nplain v2\n"
	f.publish("alpha", files)
	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := f.app.CandidateFor("lock:alpha")
	if err != nil {
		t.Fatal(err)
	}
	lockFolder := func(rel string) {
		t.Helper()
		dir := f.home.Path(rel)
		if err := os.Chmod(dir, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}

	lockFolder(".agents/skills/alpha/docs")
	got, err := f.app.CapabilitiesForReview(ctx, c.ID)
	if err != nil {
		t.Fatalf("with an unreadable subfolder: %v", err)
	}
	if un := got.Skills[0].Comparison.UnanalyzedRemoved; !slices.Contains(un, "docs") {
		t.Errorf("UnanalyzedRemoved = %v, want docs", un)
	}

	lockFolder(".agents/skills/alpha")
	if got, err := f.app.CapabilitiesForReview(ctx, c.ID); err == nil {
		t.Errorf("with the skill folder unreadable: no error, got %+v", got)
	}
}
