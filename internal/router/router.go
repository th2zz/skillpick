// Package router orchestrates repository-context detection, hybrid skill ranking, and token accounting.
package router

import (
	"context"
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
	retriever      index.Retriever
	baselineTokens int
}

// New constructs a Router over the supplied skills and retrieval configuration.
func New(skills []skill.Skill, cfg index.Config) *Router {
	byName := make(map[string]skill.Skill, len(skills))
	baseline := 0
	for _, sk := range skills {
		byName[sk.Name] = sk
		baseline += sk.Level1Tokens
	}
	return &Router{
		skills:         skills,
		byName:         byName,
		retriever:      index.NewHybridRetriever(skills, cfg),
		baselineTokens: baseline,
	}
}

// Skills returns all indexed skills.
func (r *Router) Skills() []skill.Skill {
	return r.skills
}

// Find returns a skill by exact name.
func (r *Router) Find(name string) (skill.Skill, bool) {
	sk, ok := r.byName[name]
	return sk, ok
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
