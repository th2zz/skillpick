// Package router orchestrates repository-context detection, hybrid skill ranking, and token accounting.
package router

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	repocontext "github.com/th2zz/skillpick/internal/context"
	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/skill"
)

// MetaSkillTokens is the estimated always-on Level-1 token cost of the skillpick meta-skill.
const MetaSkillTokens = 90

// Request describes one skill routing query.
type Request struct {
	Query        string     `json:"query"`
	CWD          string     `json:"cwd,omitempty"`
	ExtraSignals []string   `json:"extra_signals,omitempty"`
	Limit        int        `json:"limit,omitempty"`
	Mode         index.Mode `json:"mode,omitempty"`
}

// Result holds ranked matches, abstention status, latency, and token telemetry.
type Result struct {
	Query          string              `json:"query"`
	Signals        []string            `json:"signals,omitempty"`
	Matches        []index.ScoredSkill `json:"matches,omitempty"`
	Abstained      bool                `json:"abstained"`
	LatencyMicros  int64               `json:"latency_micros"`
	BaselineTokens int                 `json:"baseline_tokens"`
	RoutedTokens   int                 `json:"routed_tokens"`
}

// Router routes user prompts and repository context to relevant skills.
type Router struct {
	skills         []skill.Skill
	byName         map[string]skill.Skill
	byPath         map[string]skill.Skill
	byDir          map[string]skill.Skill
	retriever      index.Retriever
	baselineTokens int
}

// New constructs a Router over the supplied skills and retrieval configuration.
func New(skills []skill.Skill, cfg index.Config) *Router {
	copied := make([]skill.Skill, len(skills))
	copy(copied, skills)

	byName := make(map[string]skill.Skill, len(copied))
	byPath := make(map[string]skill.Skill, len(copied))
	byDir := make(map[string]skill.Skill, len(copied))
	baseline := 0
	for _, sk := range copied {
		if _, exists := byName[sk.Name]; !exists {
			byName[sk.Name] = sk
		}
		if p := cleanLookupPath(sk.Path); p != "" {
			byPath[p] = sk
		}
		if d := cleanLookupPath(sk.Dir); d != "" {
			byDir[d] = sk
		}
		baseline += sk.Level1Tokens
	}
	return &Router{
		skills:         copied,
		byName:         byName,
		byPath:         byPath,
		byDir:          byDir,
		retriever:      index.NewHybridRetriever(copied, cfg),
		baselineTokens: baseline,
	}
}

// Skills returns all indexed skills.
func (r *Router) Skills() []skill.Skill {
	return r.skills
}

// RegisterShadowed registers overridden skill copies for exact-path or exact-dir lookup via Find
// without adding them to search candidates, name lookups, or baseline token accounting.
func (r *Router) RegisterShadowed(shadowed []skill.Skill) {
	for _, sk := range shadowed {
		if p := cleanLookupPath(sk.Path); p != "" {
			if _, exists := r.byPath[p]; !exists {
				r.byPath[p] = sk
			}
		}
		if d := cleanLookupPath(sk.Dir); d != "" {
			if _, exists := r.byDir[d]; !exists {
				r.byDir[d] = sk
			}
		}
	}
}

// Find returns a skill by exact name, SKILL.md path, or skill directory path.
func (r *Router) Find(ref string) (skill.Skill, bool) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return skill.Skill{}, false
	}
	if sk, ok := r.byName[trimmed]; ok {
		return sk, true
	}
	if clean := cleanLookupPath(trimmed); clean != "" {
		if sk, ok := r.byPath[clean]; ok {
			return sk, true
		}
		if sk, ok := r.byDir[clean]; ok {
			return sk, true
		}
	}
	return skill.Skill{}, false
}

// Route ranks matching skills for req and records latency and token overhead.
func (r *Router) Route(ctx context.Context, req Request) (Result, error) {
	start := time.Now()
	limit := req.Limit
	if limit <= 0 {
		limit = 3
	}
	signals := repocontext.Detect(req.CWD, req.ExtraSignals)
	matches, abstained, err := r.retriever.Search(ctx, req.Query, signals, limit, req.Mode)
	elapsed := time.Since(start).Microseconds()
	if err != nil {
		return Result{}, err
	}

	routedTokens := MetaSkillTokens
	if !abstained {
		for _, m := range matches {
			routedTokens += m.Skill.Level1Tokens
		}
	}

	return Result{
		Query:          req.Query,
		Signals:        signals.Tags,
		Matches:        matches,
		Abstained:      abstained,
		LatencyMicros:  elapsed,
		BaselineTokens: r.baselineTokens,
		RoutedTokens:   routedTokens,
	}, nil
}

func cleanLookupPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return filepath.Clean(trimmed)
	}
	return abs
}
