// Package router orchestrates repository-context detection, hybrid skill ranking, and token accounting.
package router

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	repocontext "github.com/th2zz/skillpick/internal/context"
	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/skill"
)

// MetaSkillTokens is the estimated always-on Level-1 token cost of the skillpick meta-skill.
const MetaSkillTokens = 90

var (
	ErrSkillNotFound  = errors.New("unknown skill")
	ErrAmbiguousSkill = errors.New("ambiguous skill name")
)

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
	byID           map[string]skill.Skill
	byPath         map[string]skill.Skill
	byDir          map[string]skill.Skill
	byName         map[string][]skill.Skill
	retriever      index.Retriever
	baselineTokens int
}

// New constructs a Router over the supplied skills and retrieval configuration.
func New(skills []skill.Skill, cfg index.Config) *Router {
	copied := make([]skill.Skill, len(skills))
	copy(copied, skills)

	needsIDs := false
	for _, sk := range copied {
		if strings.TrimSpace(sk.ID) == "" {
			needsIDs = true
			break
		}
	}
	if needsIDs {
		skill.AssignIDs(copied)
	}

	byID := make(map[string]skill.Skill, len(copied))
	byPath := make(map[string]skill.Skill, len(copied))
	byDir := make(map[string]skill.Skill, len(copied))
	byName := make(map[string][]skill.Skill, len(copied))
	baseline := 0
	for _, sk := range copied {
		if sk.ID != "" {
			byID[sk.ID] = sk
		}
		if p := cleanLookupPath(sk.Path); p != "" {
			byPath[p] = sk
		}
		if d := cleanLookupPath(sk.Dir); d != "" {
			byDir[d] = sk
		}
		byName[sk.Name] = append(byName[sk.Name], sk)
		baseline += sk.Level1Tokens
	}
	return &Router{
		skills:         copied,
		byID:           byID,
		byPath:         byPath,
		byDir:          byDir,
		byName:         byName,
		retriever:      index.NewHybridRetriever(copied, cfg),
		baselineTokens: baseline,
	}
}

// Skills returns all indexed skills.
func (r *Router) Skills() []skill.Skill {
	return r.skills
}

// Resolve resolves a skill by exact ID, file/directory path, or unique Name.
func (r *Router) Resolve(ref string) (skill.Skill, []skill.Skill, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return skill.Skill{}, nil, fmt.Errorf("%w: empty reference", ErrSkillNotFound)
	}
	if sk, ok := r.byID[trimmed]; ok {
		return sk, nil, nil
	}
	if clean := cleanLookupPath(trimmed); clean != "" {
		if sk, ok := r.byPath[clean]; ok {
			return sk, nil, nil
		}
		if sk, ok := r.byDir[clean]; ok {
			return sk, nil, nil
		}
	}
	matches := r.byName[trimmed]
	switch len(matches) {
	case 0:
		return skill.Skill{}, nil, fmt.Errorf("%w: %s", ErrSkillNotFound, trimmed)
	case 1:
		return matches[0], nil, nil
	default:
		out := make([]skill.Skill, len(matches))
		copy(out, matches)
		return skill.Skill{}, out, fmt.Errorf("%w: %s", ErrAmbiguousSkill, trimmed)
	}
}

// Find returns a skill by unambiguous reference (ID, path, or unique name).
func (r *Router) Find(ref string) (skill.Skill, bool) {
	sk, _, err := r.Resolve(ref)
	return sk, err == nil
}

// DuplicateNames returns the count of skill names that have more than one distinct copy.
func (r *Router) DuplicateNames() int {
	dups := 0
	for _, list := range r.byName {
		if len(list) > 1 {
			dups++
		}
	}
	return dups
}

// DisambiguationHint formats candidate copies for callers encountering ErrAmbiguousSkill.
func DisambiguationHint(name string, matches []skill.Skill) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ambiguous skill name %q matches %d copies; load by exact id or path:\n", name, len(matches))
	for _, sk := range matches {
		fmt.Fprintf(&b, "- id=%s", sk.ID)
		if sk.Scope != "" || sk.Source != "" {
			fmt.Fprintf(&b, " [scope=%s source=%s]", nonEmptyOr(sk.Scope, "-"), nonEmptyOr(sk.Source, "-"))
		}
		if sk.Path != "" {
			fmt.Fprintf(&b, " path=%s", sk.Path)
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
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

func nonEmptyOr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
