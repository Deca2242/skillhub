package github_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

type concurrentRunner struct {
	mu      sync.Mutex
	handler func(cmd ports.Command) (ports.Result, error)
}

func (r *concurrentRunner) Run(_ context.Context, cmd ports.Command) (ports.Result, error) {
	return r.handler(cmd)
}

func TestETagCacheConcurrentAccess(t *testing.T) {
	p := newTestPaths(t)
	var mu sync.Mutex
	seenETag := map[string]bool{}
	runner := &concurrentRunner{
		handler: func(cmd ports.Command) (ports.Result, error) {
			endpoint := cmd.Args[len(cmd.Args)-1]
			hasIfNoneMatch := false
			for i, a := range cmd.Args {
				if a == "-H" && i+1 < len(cmd.Args) && cmd.Args[i+1] == `If-None-Match: "etag-1"` {
					hasIfNoneMatch = true
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if hasIfNoneMatch && seenETag[endpoint] {
				return ports.Result{
					Stdout: ghAPIResp("304 Not Modified", nil, nil),
				}, nil
			}
			seenETag[endpoint] = true
			return ports.Result{
				Stdout: ghAPIResp("200 OK", map[string]string{"ETag": `"etag-1"`}, []byte(`{"default_branch":"main"}`)),
			}, nil
		},
	}

	client, err := github.New(runner, p)
	if err != nil {
		t.Fatalf("github.New: %v", err)
	}

	const workers = 16
	const iters = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers*iters)
	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range iters {
				repo := fmt.Sprintf("owner/repo-%d", (id+j)%4)
				branch, err := client.DefaultBranch(context.Background(), repo)
				if err != nil {
					errs <- fmt.Errorf("%s: %w", repo, err)
					return
				}
				if branch != "main" {
					errs <- fmt.Errorf("%s: branch = %q, want main", repo, branch)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(p.ETagsFile())
	if err != nil {
		t.Fatalf("read etags.json: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("etags.json is not valid JSON: %v", err)
	}
	if len(decoded) != 4 {
		t.Errorf("cached entries = %d, want 4", len(decoded))
	}
	_ = fakes.NewProcessRunner
}
