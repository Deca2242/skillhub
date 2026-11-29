package github_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func treeSHAForIndex(i int) string {
	return fmt.Sprintf("%040x", i+1)
}

func TestTreeRejectsUnsafeEntryPaths(t *testing.T) {
	const (
		repo      = "owner/repo"
		commitSHA = "1111111111111111111111111111111111111111"
		rootSHA   = "2222222222222222222222222222222222222222"
	)

	cases := []struct {
		name    string
		entries []treeEntryJSON
	}{
		{
			name: "empty tree path would self-link root",
			entries: []treeEntryJSON{
				{Path: "", Mode: "040000", Type: "tree", SHA: rootSHA},
			},
		},
		{
			name: "empty blob path",
			entries: []treeEntryJSON{
				{Path: "", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(10)},
			},
		},
		{
			name: "dot path",
			entries: []treeEntryJSON{
				{Path: ".", Mode: "040000", Type: "tree", SHA: treeSHAForIndex(11)},
			},
		},
		{
			name: "absolute path",
			entries: []treeEntryJSON{
				{Path: "/etc/passwd", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(12)},
			},
		},
		{
			name: "dotdot prefix",
			entries: []treeEntryJSON{
				{Path: "../escape", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(13)},
			},
		},
		{
			name: "dotdot middle segment",
			entries: []treeEntryJSON{
				{Path: "skills/../escape", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(14)},
			},
		},
		{
			name: "dot middle segment",
			entries: []treeEntryJSON{
				{Path: "skills/./a", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(15)},
			},
		},
		{
			name: "empty middle segment",
			entries: []treeEntryJSON{
				{Path: "skills//a", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(16)},
			},
		},
		{
			name: "trailing slash",
			entries: []treeEntryJSON{
				{Path: "skills/", Mode: "040000", Type: "tree", SHA: treeSHAForIndex(17)},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := fakes.NewProcessRunner()
			p := newTestPaths(t)
			client, err := github.New(runner, p)
			if err != nil {
				t.Fatalf("github.New: %v", err)
			}

			runner.Expect(
				ports.Command{Name: "gh", Args: []string{"api", "-i", fmt.Sprintf("repos/%s/git/commits/%s", repo, commitSHA)}},
				ports.Result{Stdout: ghAPIResp("200 OK", nil, fmt.Appendf(nil, `{"sha":%q,"tree":{"sha":%q}}`, commitSHA, rootSHA))},
				nil,
			)
			payload, err := json.Marshal(struct {
				SHA       string          `json:"sha"`
				Tree      []treeEntryJSON `json:"tree"`
				Truncated bool            `json:"truncated"`
			}{SHA: rootSHA, Tree: tc.entries, Truncated: false})
			if err != nil {
				t.Fatal(err)
			}
			runner.Expect(
				ports.Command{Name: "gh", Args: []string{"api", "-i", fmt.Sprintf("repos/%s/git/trees/%s?recursive=1", repo, rootSHA)}},
				ports.Result{Stdout: ghAPIResp("200 OK", nil, payload)},
				nil,
			)

			if _, err := client.Tree(context.Background(), repo, commitSHA, ""); err == nil {
				t.Fatalf("Tree() succeeded for unsafe entry path %q, want error", tc.name)
			}
		})
	}
}

func expectTruncatedRoot(t *testing.T, runner *fakes.ProcessRunner, repo, rootSHA string) {
	t.Helper()
	payload, err := json.Marshal(struct {
		SHA       string          `json:"sha"`
		Tree      []treeEntryJSON `json:"tree"`
		Truncated bool            `json:"truncated"`
	}{SHA: rootSHA, Tree: []treeEntryJSON{}, Truncated: true})
	if err != nil {
		t.Fatal(err)
	}
	runner.Expect(
		ports.Command{Name: "gh", Args: []string{"api", "-i", fmt.Sprintf("repos/%s/git/trees/%s?recursive=1", repo, rootSHA)}},
		ports.Result{Stdout: ghAPIResp("200 OK", nil, payload)},
		nil,
	)
}

func expectSingleTree(t *testing.T, runner *fakes.ProcessRunner, repo, sha string, entries []treeEntryJSON, always bool) {
	t.Helper()
	payload, err := json.Marshal(struct {
		SHA       string          `json:"sha"`
		Tree      []treeEntryJSON `json:"tree"`
		Truncated bool            `json:"truncated"`
	}{SHA: sha, Tree: entries, Truncated: false})
	if err != nil {
		t.Fatal(err)
	}
	cmd := ports.Command{Name: "gh", Args: []string{"api", "-i", fmt.Sprintf("repos/%s/git/trees/%s", repo, sha)}}
	res := ports.Result{Stdout: ghAPIResp("200 OK", nil, payload)}
	if always {
		runner.ExpectAlways(cmd, res, nil)
	} else {
		runner.Expect(cmd, res, nil)
	}
}

func TestWalkTruncatedTreeBreaksCycles(t *testing.T) {
	const repo = "owner/repo"
	shaA := treeSHAForIndex(1)
	shaB := treeSHAForIndex(2)
	blobSHA := treeSHAForIndex(3)

	t.Run("self cycle", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		expectTruncatedRoot(t, runner, repo, shaA)
		expectSingleTree(t, runner, repo, shaA, []treeEntryJSON{
			{Path: "loop", Mode: "040000", Type: "tree", SHA: shaA},
		}, true)

		if _, err := client.TreeBySHA(context.Background(), repo, shaA); err == nil {
			t.Fatal("TreeBySHA() succeeded on self-cycle, want error")
		}
	})

	t.Run("two-node cycle", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		expectTruncatedRoot(t, runner, repo, shaA)
		expectSingleTree(t, runner, repo, shaA, []treeEntryJSON{
			{Path: "b", Mode: "040000", Type: "tree", SHA: shaB},
		}, true)
		expectSingleTree(t, runner, repo, shaB, []treeEntryJSON{
			{Path: "a", Mode: "040000", Type: "tree", SHA: shaA},
		}, true)

		if _, err := client.TreeBySHA(context.Background(), repo, shaA); err == nil {
			t.Fatal("TreeBySHA() succeeded on 2-node cycle, want error")
		}
	})

	t.Run("shared sibling tree SHA is allowed (DAG not cycle)", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		expectTruncatedRoot(t, runner, repo, shaA)
		expectSingleTree(t, runner, repo, shaA, []treeEntryJSON{
			{Path: "dir1", Mode: "040000", Type: "tree", SHA: shaB},
			{Path: "dir2", Mode: "040000", Type: "tree", SHA: shaB},
		}, false)
		expectSingleTree(t, runner, repo, shaB, []treeEntryJSON{
			{Path: "file.txt", Mode: "100644", Type: "blob", SHA: blobSHA, Size: 5},
		}, true)

		got, err := client.TreeBySHA(context.Background(), repo, shaA)
		if err != nil {
			t.Fatalf("TreeBySHA() on legitimate shared subtree = %v, want nil", err)
		}
		if len(got.Nodes) != 4 {
			t.Fatalf("got %d nodes, want 4", len(got.Nodes))
		}
	})
}

func TestWalkTruncatedTreeEnforcesMaxDepth(t *testing.T) {
	const repo = "owner/repo"
	runner := fakes.NewProcessRunner()
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	rootSHA := treeSHAForIndex(0)
	expectTruncatedRoot(t, runner, repo, rootSHA)
	for i := range 70 {
		cur := treeSHAForIndex(i)
		next := treeSHAForIndex(i + 1)
		expectSingleTree(t, runner, repo, cur, []treeEntryJSON{
			{Path: fmt.Sprintf("d%d", i), Mode: "040000", Type: "tree", SHA: next},
		}, false)
	}

	_, err = client.TreeBySHA(context.Background(), repo, rootSHA)
	if err == nil {
		t.Fatal("TreeBySHA() succeeded past max depth, want error")
	}
	if !strings.Contains(err.Error(), "depth") {
		t.Fatalf("TreeBySHA() error = %v, want depth limit error", err)
	}
}

func TestWalkTruncatedTreeEnforcesMaxEntries(t *testing.T) {
	const repo = "owner/repo"
	runner := fakes.NewProcessRunner()
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	rootSHA := treeSHAForIndex(0)
	expectTruncatedRoot(t, runner, repo, rootSHA)

	entries := make([]treeEntryJSON, 50001)
	blobSHA := treeSHAForIndex(999999)
	for i := range entries {
		entries[i] = treeEntryJSON{
			Path: fmt.Sprintf("f-%05d.txt", i),
			Mode: "100644",
			Type: "blob",
			SHA:  blobSHA,
			Size: 1,
		}
	}
	expectSingleTree(t, runner, repo, rootSHA, entries, false)

	_, err = client.TreeBySHA(context.Background(), repo, rootSHA)
	if err == nil {
		t.Fatal("TreeBySHA() succeeded past max entries, want error")
	}
	if !strings.Contains(err.Error(), "entries") {
		t.Fatalf("TreeBySHA() error = %v, want entries limit error", err)
	}
}

func TestWalkTruncatedTreeRejectsInvalidSegmentInEntry(t *testing.T) {
	const repo = "owner/repo"
	rootSHA := treeSHAForIndex(0)
	badSHA := treeSHAForIndex(1)

	for _, badPath := range []string{"", ".", "..", "a/b"} {
		t.Run(badPath, func(t *testing.T) {
			runner := fakes.NewProcessRunner()
			client, err := github.New(runner, newTestPaths(t))
			if err != nil {
				t.Fatal(err)
			}
			expectTruncatedRoot(t, runner, repo, rootSHA)
			expectSingleTree(t, runner, repo, rootSHA, []treeEntryJSON{
				{Path: badPath, Mode: "100644", Type: "blob", SHA: badSHA, Size: 1},
			}, false)

			if _, err := client.TreeBySHA(context.Background(), repo, rootSHA); err == nil {
				t.Fatalf("TreeBySHA() succeeded for invalid segment %q, want error", badPath)
			}
		})
	}
}

func expectRecursiveTree(t *testing.T, runner *fakes.ProcessRunner, repo, rootSHA string, entries []treeEntryJSON) {
	t.Helper()
	payload, err := json.Marshal(struct {
		SHA       string          `json:"sha"`
		Tree      []treeEntryJSON `json:"tree"`
		Truncated bool            `json:"truncated"`
	}{SHA: rootSHA, Tree: entries, Truncated: false})
	if err != nil {
		t.Fatal(err)
	}
	runner.Expect(
		ports.Command{Name: "gh", Args: []string{"api", "-i", fmt.Sprintf("repos/%s/git/trees/%s?recursive=1", repo, rootSHA)}},
		ports.Result{Stdout: ghAPIResp("200 OK", nil, payload)},
		nil,
	)
}

func expectCommitTree(t *testing.T, runner *fakes.ProcessRunner, repo, commitSHA, rootSHA string) {
	t.Helper()
	runner.Expect(
		ports.Command{Name: "gh", Args: []string{"api", "-i", fmt.Sprintf("repos/%s/git/commits/%s", repo, commitSHA)}},
		ports.Result{Stdout: ghAPIResp("200 OK", nil, fmt.Appendf(nil, `{"sha":%q,"tree":{"sha":%q}}`, commitSHA, rootSHA))},
		nil,
	)
}

func TestBuildTreeFromRecursiveEnforcesMaxEntries(t *testing.T) {
	const (
		repo      = "owner/repo"
		commitSHA = "1111111111111111111111111111111111111111"
		rootSHA   = "2222222222222222222222222222222222222222"
	)
	blobSHA := treeSHAForIndex(999999)
	subSHA := treeSHAForIndex(888888)

	t.Run("root tree exceeds max entries", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		entries := make([]treeEntryJSON, 50001)
		for i := range entries {
			entries[i] = treeEntryJSON{
				Path: fmt.Sprintf("f-%05d.txt", i),
				Mode: "100644",
				Type: "blob",
				SHA:  blobSHA,
				Size: 1,
			}
		}
		expectRecursiveTree(t, runner, repo, rootSHA, entries)

		_, err = client.TreeBySHA(context.Background(), repo, rootSHA)
		if err == nil {
			t.Fatal("TreeBySHA() succeeded past max entries, want error")
		}
		if !strings.Contains(err.Error(), "entries") {
			t.Fatalf("TreeBySHA() error = %v, want entries limit error", err)
		}
	})

	t.Run("subPath filters small subtree from oversized recursive tree", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		entries := make([]treeEntryJSON, 50001)
		entries[0] = treeEntryJSON{Path: "skills", Mode: "040000", Type: "tree", SHA: subSHA}
		entries[1] = treeEntryJSON{Path: "skills/SKILL.md", Mode: "100644", Type: "blob", SHA: blobSHA, Size: 1}
		for i := 2; i < len(entries); i++ {
			entries[i] = treeEntryJSON{
				Path: fmt.Sprintf("other-%05d.txt", i),
				Mode: "100644",
				Type: "blob",
				SHA:  blobSHA,
				Size: 1,
			}
		}
		expectCommitTree(t, runner, repo, commitSHA, rootSHA)
		expectRecursiveTree(t, runner, repo, rootSHA, entries)

		_, err = client.Tree(context.Background(), repo, commitSHA, "skills")
		if err == nil {
			t.Fatal("Tree() succeeded on oversized recursive response, want error")
		}
		if !strings.Contains(err.Error(), "entries") {
			t.Fatalf("Tree() error = %v, want entries limit error", err)
		}
	})
}

func TestBuildTreeFromRecursiveEnforcesMaxDepth(t *testing.T) {
	const (
		repo      = "owner/repo"
		commitSHA = "1111111111111111111111111111111111111111"
		rootSHA   = "2222222222222222222222222222222222222222"
	)

	makeChain := func(levels int) ([]treeEntryJSON, string) {
		entries := make([]treeEntryJSON, 0, levels+1)
		parts := make([]string, 0, levels)
		for i := range levels {
			parts = append(parts, fmt.Sprintf("d%d", i))
			entries = append(entries, treeEntryJSON{
				Path: strings.Join(parts, "/"),
				Mode: "040000",
				Type: "tree",
				SHA:  treeSHAForIndex(i + 1),
			})
		}
		full := strings.Join(parts, "/")
		entries = append(entries, treeEntryJSON{
			Path: full + "/file.txt",
			Mode: "100644",
			Type: "blob",
			SHA:  treeSHAForIndex(999),
			Size: 1,
		})
		return entries, full
	}

	t.Run("depth 64 with blob at depth 64 succeeds", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		entries, _ := makeChain(64)
		expectRecursiveTree(t, runner, repo, rootSHA, entries)

		got, err := client.TreeBySHA(context.Background(), repo, rootSHA)
		if err != nil {
			t.Fatalf("TreeBySHA() at depth 64 = %v, want nil", err)
		}
		if len(got.Nodes) != 65 {
			t.Fatalf("got %d nodes, want 65", len(got.Nodes))
		}
	})

	t.Run("tree past max depth 64 fails", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		entries, _ := makeChain(65)
		expectRecursiveTree(t, runner, repo, rootSHA, entries)

		_, err = client.TreeBySHA(context.Background(), repo, rootSHA)
		if err == nil {
			t.Fatal("TreeBySHA() succeeded past max depth, want error")
		}
		if !strings.Contains(err.Error(), "depth") {
			t.Fatalf("TreeBySHA() error = %v, want depth limit error", err)
		}
	})

	t.Run("orphan deep blob past max depth fails", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		parts := make([]string, 65)
		for i := range parts {
			parts[i] = fmt.Sprintf("d%d", i)
		}
		entries := []treeEntryJSON{
			{Path: strings.Join(parts, "/") + "/file.txt", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(999), Size: 1},
		}
		expectRecursiveTree(t, runner, repo, rootSHA, entries)

		_, err = client.TreeBySHA(context.Background(), repo, rootSHA)
		if err == nil {
			t.Fatal("TreeBySHA() succeeded on deep orphan blob, want error")
		}
		if !strings.Contains(err.Error(), "depth") {
			t.Fatalf("TreeBySHA() error = %v, want depth limit error", err)
		}
	})

	t.Run("subPath deeper than max depth fails", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		entries, deepSubPath := makeChain(65)
		expectCommitTree(t, runner, repo, commitSHA, rootSHA)
		expectRecursiveTree(t, runner, repo, rootSHA, entries)

		_, err = client.Tree(context.Background(), repo, commitSHA, deepSubPath)
		if err == nil {
			t.Fatal("Tree() succeeded with subPath past max depth, want error")
		}
		if !strings.Contains(err.Error(), "depth") {
			t.Fatalf("Tree() error = %v, want depth limit error", err)
		}
	})
}

func TestResolveSubtreeSHAEnforcesDepthEntriesAndCycles(t *testing.T) {
	const (
		repo      = "owner/repo"
		commitSHA = "1111111111111111111111111111111111111111"
		rootSHA   = "2222222222222222222222222222222222222222"
	)

	t.Run("subPath deeper than max depth fails before walking", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		parts := make([]string, 65)
		for i := range parts {
			parts[i] = fmt.Sprintf("d%d", i)
		}
		expectCommitTree(t, runner, repo, commitSHA, rootSHA)
		expectTruncatedRoot(t, runner, repo, rootSHA)

		_, err = client.Tree(context.Background(), repo, commitSHA, strings.Join(parts, "/"))
		if err == nil {
			t.Fatal("Tree() succeeded for subPath past max depth, want error")
		}
		if !strings.Contains(err.Error(), "depth") {
			t.Fatalf("Tree() error = %v, want depth limit error", err)
		}
	})

	t.Run("intermediate tree exceeding max entries fails", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		expectCommitTree(t, runner, repo, commitSHA, rootSHA)
		expectTruncatedRoot(t, runner, repo, rootSHA)

		entries := make([]treeEntryJSON, 50001)
		entries[0] = treeEntryJSON{Path: "target", Mode: "040000", Type: "tree", SHA: treeSHAForIndex(50)}
		blobSHA := treeSHAForIndex(999999)
		for i := 1; i < len(entries); i++ {
			entries[i] = treeEntryJSON{
				Path: fmt.Sprintf("f-%05d.txt", i),
				Mode: "100644",
				Type: "blob",
				SHA:  blobSHA,
				Size: 1,
			}
		}
		expectSingleTree(t, runner, repo, rootSHA, entries, false)

		_, err = client.Tree(context.Background(), repo, commitSHA, "target")
		if err == nil {
			t.Fatal("Tree() succeeded on intermediate tree exceeding max entries, want error")
		}
		if !strings.Contains(err.Error(), "entries") {
			t.Fatalf("Tree() error = %v, want entries limit error", err)
		}
	})

	t.Run("cycle during subpath resolution fails", func(t *testing.T) {
		runner := fakes.NewProcessRunner()
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		expectCommitTree(t, runner, repo, commitSHA, rootSHA)
		expectTruncatedRoot(t, runner, repo, rootSHA)
		expectSingleTree(t, runner, repo, rootSHA, []treeEntryJSON{
			{Path: "a", Mode: "040000", Type: "tree", SHA: rootSHA},
		}, true)

		_, err = client.Tree(context.Background(), repo, commitSHA, "a/a/leaf")
		if err == nil {
			t.Fatal("Tree() succeeded on subpath cycle, want error")
		}
		if !strings.Contains(err.Error(), "cycle") {
			t.Fatalf("Tree() error = %v, want cycle error", err)
		}
	})
}

func TestWalkTruncatedTreeEnforcesMaxRequests(t *testing.T) {
	const repo = "owner/repo"
	runner := fakes.NewProcessRunner()
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	rootSHA := treeSHAForIndex(0)
	expectTruncatedRoot(t, runner, repo, rootSHA)

	const numDirs = 205
	rootEntries := make([]treeEntryJSON, numDirs)
	blobSHA := treeSHAForIndex(999999)
	for i := range numDirs {
		dirSHA := treeSHAForIndex(i + 1)
		rootEntries[i] = treeEntryJSON{
			Path: fmt.Sprintf("dir-%03d", i),
			Mode: "040000",
			Type: "tree",
			SHA:  dirSHA,
		}
		expectSingleTree(t, runner, repo, dirSHA, []treeEntryJSON{
			{Path: "file.txt", Mode: "100644", Type: "blob", SHA: blobSHA, Size: 1},
		}, false)
	}
	expectSingleTree(t, runner, repo, rootSHA, rootEntries, false)

	_, err = client.TreeBySHA(context.Background(), repo, rootSHA)
	if err == nil {
		t.Fatal("TreeBySHA() succeeded past max requests, want error")
	}
	if !strings.Contains(err.Error(), "requests") {
		t.Fatalf("TreeBySHA() error = %v, want requests limit error", err)
	}
	// 1 recursive root call + 200 subtree subrequests = 201 total calls.
	if gotCalls := len(runner.Commands()); gotCalls > 201 {
		t.Fatalf("made %d runner calls, want at most 201", gotCalls)
	}
}
