package index

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	repocontext "github.com/th2zz/skillpick/internal/context"
	"github.com/th2zz/skillpick/internal/skill"
)

func TestTokenizeTechnicalIdentifiers(t *testing.T) {
	toks := UniqueTokens("Fix useEffect in agent_loadout-config ts e2e")
	want := map[string]bool{
		"useeffect":  true,
		"effect":     true,
		"typescript": true,
		"playwright": true,
	}
	for _, tok := range toks {
		delete(want, tok)
	}
	if len(want) > 0 {
		t.Fatalf("missing expected tokens %v in %v", want, toks)
	}
}

func TestHybridRetrieverRanksAndAbstains(t *testing.T) {
	skills := []skill.Skill{
		{
			Name:        "git-worktree",
			Description: "Create, list, and clean up isolated git worktree checkouts.",
			Headings:    []string{"Worktree lifecycle"},
			Body:        "Use git worktree add and remove safely.",
		},
		{
			Name:        "postgres-tuning",
			Description: "Analyze slow PostgreSQL queries with EXPLAIN ANALYZE and indexes.",
			Headings:    []string{"Query plans"},
			Body:        "Inspect sequential scans and btree indexes.",
		},
	}

	ret := NewHybridRetriever(skills, DefaultConfig())
	matches, abstained, err := ret.Search(context.Background(), "create a wt for my branch", repocontext.Signals{}, 3, ModeHybrid)
	if err != nil || abstained || len(matches) == 0 || matches[0].Skill.Name != "git-worktree" {
		t.Fatalf("expected git-worktree, got matches=%v abstained=%v err=%v", matches, abstained, err)
	}

	_, abstained, err = ret.Search(context.Background(), "hello good morning how is the weather", repocontext.Signals{}, 3, ModeHybrid)
	if err != nil || !abstained {
		t.Fatalf("expected abstention on generic greeting, abstained=%v err=%v", abstained, err)
	}
}

func TestVectorEmbedderWithDiskCache(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		data := make([]map[string]any, len(req.Input))
		for i, text := range req.Input {
			vec := []float32{0.1, 0.9}
			if len(text) > 0 && text[0] == 'g' {
				vec = []float32{0.9, 0.1}
			}
			data[i] = map[string]any{"index": i, "embedding": vec}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer srv.Close()

	cached := &CachedEmbedder{
		Inner:     &OpenAIEmbedder{BaseURL: srv.URL},
		CacheFile: filepath.Join(t.TempDir(), "vecs.json"),
	}
	cfg := DefaultConfig()
	cfg.Embedder = cached
	skills := []skill.Skill{
		{Name: "go-concurrency", Description: "Go channels and goroutines"},
		{Name: "sql-schema", Description: "Database normalization"},
	}
	ret := NewHybridRetriever(skills, cfg)
	matches, abstained, err := ret.Search(context.Background(), "goroutine leaks", repocontext.Signals{}, 2, ModeHybridVector)
	if err != nil || abstained || len(matches) == 0 || matches[0].Skill.Name != "go-concurrency" {
		t.Fatalf("vector search failed: matches=%v abstained=%v err=%v", matches, abstained, err)
	}
	if calls == 0 {
		t.Fatal("expected embedder HTTP calls")
	}
	prevCalls := calls
	_, _, _ = ret.Search(context.Background(), "goroutine leaks", repocontext.Signals{}, 2, ModeHybridVector)
	if calls != prevCalls {
		t.Fatalf("expected disk cache hit for repeated query, calls %d -> %d", prevCalls, calls)
	}
}
