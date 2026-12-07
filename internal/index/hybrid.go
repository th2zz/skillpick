package index

import (
	"context"
	"sort"
	"strings"

	repocontext "github.com/th2zz/skillpick/internal/context"
	"github.com/th2zz/skillpick/internal/skill"
)

// Mode selects the retrieval scoring configuration used by HybridRetriever.
type Mode string

const (
	ModeBM25Desc     Mode = "bm25_desc"
	ModeBM25F        Mode = "bm25f"
	ModeBM25FTrigram Mode = "bm25f_trigram"
	ModeHybrid       Mode = "hybrid"
	ModeHybridVector Mode = "hybrid_vector"
)

// Breakdown records the per-signal contribution to a skill match score.
type Breakdown struct {
	BM25F     float64 `json:"bm25f"`
	Trigram   float64 `json:"trigram"`
	Exact     float64 `json:"exact"`
	RepoBoost float64 `json:"repo_boost"`
	Vector    float64 `json:"vector"`
}

// ScoredSkill represents one ranked skill candidate.
type ScoredSkill struct {
	Skill        skill.Skill `json:"skill"`
	Score        float64     `json:"score"`
	Breakdown    Breakdown   `json:"breakdown"`
	MatchedTerms []string    `json:"matched_terms,omitempty"`
}

// Config configures scoring thresholds and optional vector retrieval.
type Config struct {
	MinScore       float64
	MinTrigramOnly float64
	MinVectorOnly  float64
	Embedder       VectorEmbedder
}

// DefaultConfig returns calibrated defaults for lexical+trigram routing and abstention.
func DefaultConfig() Config {
	return Config{
		MinScore:       0.22,
		MinTrigramOnly: 0.24,
		MinVectorOnly:  0.42,
	}
}

// Retriever ranks candidate skills for a query and repository context.
type Retriever interface {
	Search(ctx context.Context, query string, repo repocontext.Signals, limit int, mode Mode) ([]ScoredSkill, bool, error)
}

// HybridRetriever combines BM25F, character 3-grams, repository signals, and optional dense vectors.
type HybridRetriever struct {
	skills     []skill.Skill
	bm25       *BM25FIndex
	trigram    *TrigramIndex
	repoTerms  []map[string]struct{}
	docVectors [][]float32
	cfg        Config
}

// NewHybridRetriever indexes the supplied skills for hybrid retrieval.
func NewHybridRetriever(skills []skill.Skill, cfg Config) *HybridRetriever {
	if cfg.MinScore <= 0 {
		cfg.MinScore = DefaultConfig().MinScore
	}
	if cfg.MinTrigramOnly <= 0 {
		cfg.MinTrigramOnly = DefaultConfig().MinTrigramOnly
	}
	if cfg.MinVectorOnly <= 0 {
		cfg.MinVectorOnly = DefaultConfig().MinVectorOnly
	}

	repoTerms := make([]map[string]struct{}, len(skills))
	for i, sk := range skills {
		set := make(map[string]struct{})
		text := sk.Name + " " + sk.Description + " " + strings.Join(sk.Keywords, " ") + " " + strings.Join(sk.Headings, " ")
		for _, tok := range UniqueTokens(text) {
			set[tok] = struct{}{}
		}
		repoTerms[i] = set
	}

	return &HybridRetriever{
		skills:    skills,
		bm25:      NewBM25FIndex(skills),
		trigram:   NewTrigramIndex(skills),
		repoTerms: repoTerms,
		cfg:       cfg,
	}
}

// WarmVectors computes and caches document embeddings for all skills when an Embedder is configured.
func (r *HybridRetriever) WarmVectors(ctx context.Context) error {
	if r.cfg.Embedder == nil || len(r.skills) == 0 || len(r.docVectors) == len(r.skills) {
		return nil
	}
	texts := make([]string, len(r.skills))
	for i, sk := range r.skills {
		texts[i] = sk.Name + "\n" + sk.Description + "\n" + strings.Join(sk.Keywords, " ") + "\n" + strings.Join(sk.Headings, " ")
	}
	vecs, err := r.cfg.Embedder.Embed(ctx, texts)
	if err != nil {
		return err
	}
	r.docVectors = vecs
	return nil
}

// Search scores all indexed skills and returns up to limit matches plus an abstention flag.
func (r *HybridRetriever) Search(ctx context.Context, query string, repo repocontext.Signals, limit int, mode Mode) ([]ScoredSkill, bool, error) {
	if mode == "" {
		mode = ModeHybrid
	}
	if limit <= 0 {
		limit = 3
	}

	qTerms := UniqueTokens(query)
	qIdents := ExtractIdentifiers(query)
	if len(qTerms) == 0 && len(qIdents) == 0 {
		return nil, true, nil
	}

	var qVec []float32
	if mode == ModeHybridVector && r.cfg.Embedder != nil {
		if err := r.WarmVectors(ctx); err == nil {
			if qv, err := r.cfg.Embedder.Embed(ctx, []string{query}); err == nil && len(qv) == 1 {
				qVec = qv[0]
			}
		}
	}

	candidates := make([]ScoredSkill, 0, len(r.skills))
	for i, sk := range r.skills {
		var rawBM25 float64
		var matched []string
		var metaHits int
		switch mode {
		case ModeBM25Desc:
			rawBM25, matched, metaHits = r.bm25.ScoreDescriptionOnly(i, qTerms)
		default:
			rawBM25, matched, metaHits = r.bm25.ScoreAllFields(i, qTerms)
		}

		scale := 0.95
		if mode == ModeBM25Desc {
			scale = 0.65
		}
		lexScore := r.bm25.NormalizeScore(rawBM25, qTerms, scale)
		if metaHits == 0 && len(matched) > 0 {
			lexScore *= 0.35
		}
		var triScore, exactScore, repoBoost, vecScore float64

		if mode == ModeBM25FTrigram || mode == ModeHybrid || mode == ModeHybridVector {
			triScore = r.trigram.Similarity(i, query)
		}
		if mode == ModeHybrid || mode == ModeHybridVector {
			exactScore = r.bm25.ExactMatchBonus(i, sk.Name, qIdents)
			if lexScore >= 0.12 || triScore >= r.cfg.MinTrigramOnly {
				rawBoost := r.computeRepoBoost(i, repo)
				lexScale := lexScore * 2.0
				if lexScale > 1.0 {
					lexScale = 1.0
				}
				repoBoost = rawBoost * lexScale
			}
		}
		if mode == ModeHybridVector && len(qVec) > 0 && i < len(r.docVectors) {
			cos := CosineSimilarity(qVec, r.docVectors[i])
			if cos > 0 {
				vecScore = cos
			}
		}

		var total float64
		switch mode {
		case ModeBM25Desc, ModeBM25F:
			total = lexScore
		case ModeBM25FTrigram:
			total = 0.78*lexScore + 0.22*triScore
		case ModeHybrid:
			total = 0.68*lexScore + 0.20*triScore + 0.22*exactScore + repoBoost
		case ModeHybridVector:
			if vecScore > 0 {
				total = 0.48*lexScore + 0.14*triScore + 0.18*exactScore + 0.28*vecScore + repoBoost
			} else {
				total = 0.68*lexScore + 0.20*triScore + 0.22*exactScore + repoBoost
			}
		}

		hasEvidence := len(matched) > 0 || triScore >= r.cfg.MinTrigramOnly || vecScore >= r.cfg.MinVectorOnly
		if !hasEvidence || total <= 0 {
			continue
		}
		if len(matched) <= 1 && r.bm25.MaxTermIDF(matched) < 1.2 && triScore < r.cfg.MinTrigramOnly && vecScore < r.cfg.MinVectorOnly {
			continue
		}

		candidates = append(candidates, ScoredSkill{
			Skill: sk,
			Score: total,
			Breakdown: Breakdown{
				BM25F:     lexScore,
				Trigram:   triScore,
				Exact:     exactScore,
				RepoBoost: repoBoost,
				Vector:    vecScore,
			},
			MatchedTerms: matched,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		if candidates[i].Skill.Name != candidates[j].Skill.Name {
			return candidates[i].Skill.Name < candidates[j].Skill.Name
		}
		if candidates[i].Skill.ID != candidates[j].Skill.ID {
			return candidates[i].Skill.ID < candidates[j].Skill.ID
		}
		return candidates[i].Skill.Path < candidates[j].Skill.Path
	})

	if len(candidates) == 0 || candidates[0].Score < r.cfg.MinScore {
		return nil, true, nil
	}

	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates, false, nil
}

func (r *HybridRetriever) computeRepoBoost(docIdx int, repo repocontext.Signals) float64 {
	if len(repo.Weight) == 0 {
		return 0
	}
	docTerms := r.repoTerms[docIdx]
	var boost float64
	for tag, w := range repo.Weight {
		for _, tok := range UniqueTokens(tag) {
			if _, ok := docTerms[tok]; ok {
				boost += 0.06 * w
			}
		}
	}
	if boost > 0.15 {
		boost = 0.15
	}
	return boost
}
