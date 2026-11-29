package github

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

const (
	maxTreeDepth    = 64
	maxTreeEntries  = 50_000
	maxTreeRequests = 200
)

type rawTreeEntry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
}

type rawTreeResponse struct {
	SHA       string         `json:"sha"`
	Tree      []rawTreeEntry `json:"tree"`
	Truncated bool           `json:"truncated"`
}

func normalizeTreePath(p string) (string, error) {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" || trimmed == "." {
		return "", nil
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("invalid tree path %q: %w", p, ports.ErrRefNotFound)
	}
	return cleaned, nil
}

func buildTreeFromRecursive(resp rawTreeResponse, rootTreeSHA, subPath string) (treehash.Tree, error) {
	if len(resp.Tree) > maxTreeEntries {
		return treehash.Tree{}, fmt.Errorf("github: tree %s exceeds max entries %d", rootTreeSHA, maxTreeEntries)
	}
	rootSHA := rootTreeSHA
	var filtered []rawTreeEntry
	if subPath == "" {
		filtered = resp.Tree
	} else {
		if strings.Count(subPath, "/")+1 > maxTreeDepth {
			return treehash.Tree{}, fmt.Errorf("github: subpath %q exceeds max depth %d", subPath, maxTreeDepth)
		}
		foundTree := false
		for _, e := range resp.Tree {
			if e.Path == subPath {
				if e.Type != "tree" {
					return treehash.Tree{}, fmt.Errorf("path %q is %s, not a tree: %w", subPath, e.Type, ports.ErrRefNotFound)
				}
				rootSHA = e.SHA
				foundTree = true
				break
			}
		}
		if !foundTree {
			return treehash.Tree{}, fmt.Errorf("path %q not found: %w", subPath, ports.ErrRefNotFound)
		}
		prefix := subPath + "/"
		for _, e := range resp.Tree {
			if rel, ok := strings.CutPrefix(e.Path, prefix); ok {
				e.Path = rel
				filtered = append(filtered, e)
			}
		}
	}

	nodes, err := sortAndFlatten(filtered)
	if err != nil {
		return treehash.Tree{}, err
	}
	return treehash.Tree{SHA: rootSHA, Nodes: nodes}, nil
}

type treeWalker struct {
	client   *Client
	repo     string
	requests int
}

func (w *treeWalker) fetchSingleTree(ctx context.Context, treeSHA string) (rawTreeResponse, error) {
	if w.requests >= maxTreeRequests {
		return rawTreeResponse{}, fmt.Errorf("github: tree %s@%s exceeds max requests %d", w.repo, treeSHA, maxTreeRequests)
	}
	w.requests++
	return w.client.fetchSingleTree(ctx, w.repo, treeSHA)
}

func (c *Client) walkTruncatedTree(ctx context.Context, repo, rootSHA, subPath string) (treehash.Tree, error) {
	w := &treeWalker{client: c, repo: repo}
	targetSHA := rootSHA
	if subPath != "" {
		var err error
		targetSHA, err = w.resolveSubtreeSHA(ctx, rootSHA, subPath)
		if err != nil {
			return treehash.Tree{}, err
		}
	}
	var all []rawTreeEntry
	visiting := make(map[string]struct{})
	if err := w.collectSubtree(ctx, targetSHA, "", 0, visiting, &all); err != nil {
		return treehash.Tree{}, err
	}
	nodes, err := sortAndFlatten(all)
	if err != nil {
		return treehash.Tree{}, err
	}
	return treehash.Tree{
		SHA:   targetSHA,
		Nodes: nodes,
	}, nil
}

func (w *treeWalker) resolveSubtreeSHA(ctx context.Context, rootSHA, subPath string) (string, error) {
	segments := strings.Split(subPath, "/")
	if len(segments) > maxTreeDepth {
		return "", fmt.Errorf("github: subpath %q exceeds max depth %d", subPath, maxTreeDepth)
	}
	curSHA := rootSHA
	visited := make(map[string]struct{}, len(segments))
	inspected := 0
	for _, seg := range segments {
		if _, seen := visited[curSHA]; seen {
			return "", fmt.Errorf("github: cycle detected resolving subpath %q at %s@%s", subPath, w.repo, curSHA)
		}
		visited[curSHA] = struct{}{}
		resp, err := w.fetchSingleTree(ctx, curSHA)
		if err != nil {
			return "", err
		}
		if resp.Truncated {
			return "", fmt.Errorf("github: non-recursive tree %s@%s was truncated", w.repo, curSHA)
		}
		if len(resp.Tree) > maxTreeEntries-inspected {
			return "", fmt.Errorf("github: tree %s@%s exceeds max entries %d", w.repo, curSHA, maxTreeEntries)
		}
		inspected += len(resp.Tree)
		var next *rawTreeEntry
		for i := range resp.Tree {
			if resp.Tree[i].Path == seg {
				next = &resp.Tree[i]
				break
			}
		}
		if next == nil || next.Type != "tree" {
			return "", fmt.Errorf("path %q not found: %w", subPath, ports.ErrRefNotFound)
		}
		curSHA = next.SHA
	}
	return curSHA, nil
}

func (w *treeWalker) collectSubtree(ctx context.Context, treeSHA, prefix string, depth int, visiting map[string]struct{}, out *[]rawTreeEntry) error {
	if depth > maxTreeDepth {
		return fmt.Errorf("github: tree %s@%s exceeds max depth %d", w.repo, treeSHA, maxTreeDepth)
	}
	if _, seen := visiting[treeSHA]; seen {
		return fmt.Errorf("github: cycle detected in tree %s@%s", w.repo, treeSHA)
	}
	visiting[treeSHA] = struct{}{}
	defer delete(visiting, treeSHA)

	resp, err := w.fetchSingleTree(ctx, treeSHA)
	if err != nil {
		return err
	}
	if resp.Truncated {
		return fmt.Errorf("github: non-recursive tree %s@%s was truncated", w.repo, treeSHA)
	}
	for _, e := range resp.Tree {
		if e.Path == "" || e.Path == "." || e.Path == ".." || strings.ContainsRune(e.Path, '/') {
			return fmt.Errorf("github: invalid tree entry path %q in %s@%s", e.Path, w.repo, treeSHA)
		}
		if len(*out) >= maxTreeEntries {
			return fmt.Errorf("github: tree %s@%s exceeds max entries %d", w.repo, treeSHA, maxTreeEntries)
		}
		rel := e.Path
		if prefix != "" {
			rel = prefix + "/" + e.Path
		}
		entry := e
		entry.Path = rel
		*out = append(*out, entry)
		if e.Type == "tree" {
			if err := w.collectSubtree(ctx, e.SHA, rel, depth+1, visiting, out); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Client) fetchSingleTree(ctx context.Context, repo, treeSHA string) (rawTreeResponse, error) {
	endpoint := fmt.Sprintf("repos/%s/git/trees/%s", repo, treeSHA)
	body, err := c.get(ctx, endpoint, "", false)
	if err != nil {
		return rawTreeResponse{}, c.disambiguateNotFound(ctx, repo, err)
	}
	var resp rawTreeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return rawTreeResponse{}, fmt.Errorf("github: decode tree %s@%s: %w", repo, treeSHA, err)
	}
	return resp, nil
}

type dirItem struct {
	name     string
	node     treehash.Node
	children []*dirItem
}

func validateTreeEntryPath(p string, isTree bool) error {
	if p == "" || p == "." || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return fmt.Errorf("github: invalid tree entry path %q", p)
	}
	segs := 0
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("github: invalid tree entry path %q", p)
		}
		segs++
	}
	maxSegs := maxTreeDepth + 1
	if isTree {
		maxSegs = maxTreeDepth
	}
	if segs > maxSegs {
		return fmt.Errorf("github: tree entry path %q exceeds max depth %d", p, maxTreeDepth)
	}
	return nil
}

func sortAndFlatten(entries []rawTreeEntry) ([]treehash.Node, error) {
	if len(entries) > maxTreeEntries {
		return nil, fmt.Errorf("github: tree exceeds max entries %d", maxTreeEntries)
	}
	for _, e := range entries {
		if err := validateTreeEntryPath(e.Path, e.Type == "tree"); err != nil {
			return nil, err
		}
	}

	root := &dirItem{}
	dirs := map[string]*dirItem{"": root}

	// Ensure every directory item exists first.
	for _, e := range entries {
		if e.Type == "tree" {
			dirs[e.Path] = &dirItem{
				name: path.Base(e.Path),
				node: toNode(e),
			}
		}
	}
	for _, e := range entries {
		parentPath := path.Dir(e.Path)
		if parentPath == "." {
			parentPath = ""
		}
		parent := dirs[parentPath]
		if parent == nil {
			continue
		}
		if e.Type == "tree" {
			child := dirs[e.Path]
			if child == parent {
				return nil, fmt.Errorf("github: self-linking tree entry %q", e.Path)
			}
			parent.children = append(parent.children, child)
		} else {
			parent.children = append(parent.children, &dirItem{
				name: path.Base(e.Path),
				node: toNode(e),
			})
		}
	}

	var out []treehash.Node
	var visit func(d *dirItem, depth int) error
	visit = func(d *dirItem, depth int) error {
		if depth > maxTreeDepth {
			return fmt.Errorf("github: tree exceeds max depth %d", maxTreeDepth)
		}
		slices.SortFunc(d.children, func(a, b *dirItem) int {
			return strings.Compare(gitSortKey(a), gitSortKey(b))
		})
		for _, ch := range d.children {
			out = append(out, ch.node)
			if ch.node.IsTree() {
				if err := visit(ch, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(root, 0); err != nil {
		return nil, err
	}
	return out, nil
}

func gitSortKey(it *dirItem) string {
	if it.node.IsTree() {
		return it.name + "/"
	}
	return it.name
}

func toNode(e rawTreeEntry) treehash.Node {
	size := e.Size
	if e.Type == "tree" || e.Type == "commit" {
		size = 0
	}
	return treehash.Node{
		Path: e.Path,
		Mode: treehash.Mode(e.Mode),
		SHA:  e.SHA,
		Size: size,
	}
}
