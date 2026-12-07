// Package eval runs reproducible ablation benchmarks for skill routing accuracy, abstention, latency, and token savings.
package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/router"
	"github.com/th2zz/skillpick/internal/skill"
)

// Dataset describes a labeled skill-routing evaluation benchmark.
type Dataset struct {
	Name  string `json:"name"`
	Cases []Case `json:"cases"`
}

// Case is a single positive or negative routing test case.
type Case struct {
	ID         string   `json:"id"`
	Query      string   `json:"query"`
	CWDSignals []string `json:"cwd_signals,omitempty"`
	Expected   []string `json:"expected,omitempty"`
	Negative   bool     `json:"negative,omitempty"`
	Tags       []string `json:"tags,omitempty"`
}

// StrategyResult aggregates evaluation metrics for one retrieval strategy.
type StrategyResult struct {
	Strategy        string        `json:"strategy"`
	PositiveCases   int           `json:"positive_cases"`
	NegativeCases   int           `json:"negative_cases"`
	RecallAt1       float64       `json:"recall_at_1"`
	RecallAt3       float64       `json:"recall_at_3"`
	RecallAt5       float64       `json:"recall_at_5"`
	MRR             float64       `json:"mrr"`
	PrecisionAt3    float64       `json:"precision_at_3"`
	AbstentionAcc   float64       `json:"abstention_acc"`
	FalsePosRate    float64       `json:"false_positive_rate"`
	BaselineTokens  int           `json:"baseline_tokens"`
	AvgRoutedTokens float64       `json:"avg_routed_tokens"`
	TokenSavingsPct float64       `json:"token_savings_pct"`
	P50Micros       int64         `json:"p50_micros"`
	P95Micros       int64         `json:"p95_micros"`
	P99Micros       int64         `json:"p99_micros"`
	MissedPositives []CaseFailure `json:"missed_positives,omitempty"`
	FalsePositives  []CaseFailure `json:"false_positives,omitempty"`
}

// CaseFailure captures diagnostic details for a missed positive or false-positive negative case.
type CaseFailure struct {
	ID       string   `json:"id"`
	Query    string   `json:"query"`
	Expected []string `json:"expected,omitempty"`
	Got      []string `json:"got,omitempty"`
	TopScore float64  `json:"top_score,omitempty"`
}

// Report contains results across one or more evaluated strategies.
type Report struct {
	DatasetName string           `json:"dataset_name"`
	SkillCount  int              `json:"skill_count"`
	Results     []StrategyResult `json:"results"`
}

// LoadDataset reads and parses a JSON evaluation dataset.
func LoadDataset(path string) (Dataset, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Dataset{}, err
	}
	var ds Dataset
	if err := json.Unmarshal(raw, &ds); err != nil {
		return Dataset{}, err
	}
	return ds, nil
}

// Run evaluates the given modes (plus the always-on all_skills_baseline when ablation is true).
func Run(ctx context.Context, skills []skill.Skill, ds Dataset, cfg index.Config, modes []index.Mode, includeBaseline bool) (Report, error) {
	r := router.New(skills, cfg)
	baselineTokens := 0
	for _, sk := range skills {
		baselineTokens += sk.Level1Tokens
	}

	var results []StrategyResult
	if includeBaseline {
		results = append(results, evaluateBaseline(skills, ds, baselineTokens))
	}

	for _, mode := range modes {
		sr, err := evaluateMode(ctx, r, ds, mode, baselineTokens)
		if err != nil {
			return Report{}, err
		}
		results = append(results, sr)
	}

	return Report{
		DatasetName: ds.Name,
		SkillCount:  len(skills),
		Results:     results,
	}, nil
}

func evaluateBaseline(skills []skill.Skill, ds Dataset, baselineTokens int) StrategyResult {
	posCount := 0
	negCount := 0
	for _, c := range ds.Cases {
		if c.Negative || len(c.Expected) == 0 {
			negCount++
		} else {
			posCount++
		}
	}
	return StrategyResult{
		Strategy:        "all_skills_baseline",
		PositiveCases:   posCount,
		NegativeCases:   negCount,
		RecallAt1:       0,
		RecallAt3:       0,
		RecallAt5:       1.0,
		MRR:             1.0 / float64(maxInt(len(skills), 1)),
		PrecisionAt3:    1.0 / float64(maxInt(len(skills), 1)),
		AbstentionAcc:   0,
		FalsePosRate:    1.0,
		BaselineTokens:  baselineTokens,
		AvgRoutedTokens: float64(baselineTokens),
		TokenSavingsPct: 0,
	}
}

func evaluateMode(ctx context.Context, r *router.Router, ds Dataset, mode index.Mode, baselineTokens int) (StrategyResult, error) {
	var posCount, negCount int
	var hit1, hit3, hit5 int
	var mrrSum, prec3Sum float64
	var negCorrect int
	var totalRoutedTokens int
	latencies := make([]int64, 0, len(ds.Cases))
	var missed, falsePos []CaseFailure

	for _, c := range ds.Cases {
		start := time.Now()
		res, err := r.Route(ctx, router.Request{
			Query:        c.Query,
			ExtraSignals: c.CWDSignals,
			Limit:        5,
			Mode:         mode,
		})
		if err != nil {
			return StrategyResult{}, err
		}
		latencies = append(latencies, time.Since(start).Microseconds())

		top3Tokens := router.MetaSkillTokens
		for i, m := range res.Matches {
			if i >= 3 {
				break
			}
			top3Tokens += m.Skill.Level1Tokens
		}
		if res.Abstained {
			top3Tokens = router.MetaSkillTokens
		}
		totalRoutedTokens += top3Tokens

		gotNames := make([]string, len(res.Matches))
		for i, m := range res.Matches {
			gotNames[i] = m.Skill.Name
		}
		topScore := 0.0
		if len(res.Matches) > 0 {
			topScore = res.Matches[0].Score
		}

		if c.Negative || len(c.Expected) == 0 {
			negCount++
			if res.Abstained || len(res.Matches) == 0 {
				negCorrect++
			} else {
				falsePos = append(falsePos, CaseFailure{
					ID:       c.ID,
					Query:    c.Query,
					Got:      gotNames[:minInt(len(gotNames), 3)],
					TopScore: topScore,
				})
			}
			continue
		}

		posCount++
		expSet := make(map[string]struct{}, len(c.Expected))
		for _, e := range c.Expected {
			expSet[e] = struct{}{}
		}

		firstRank := 0
		hitsIn3 := 0
		for i, name := range gotNames {
			if _, ok := expSet[name]; ok {
				if firstRank == 0 {
					firstRank = i + 1
				}
				if i < 3 {
					hitsIn3++
				}
			}
		}

		if firstRank == 1 {
			hit1++
		}
		if firstRank >= 1 && firstRank <= 3 {
			hit3++
		} else {
			missed = append(missed, CaseFailure{
				ID:       c.ID,
				Query:    c.Query,
				Expected: c.Expected,
				Got:      gotNames[:minInt(len(gotNames), 3)],
				TopScore: topScore,
			})
		}
		if firstRank >= 1 && firstRank <= 5 {
			hit5++
		}
		if firstRank > 0 {
			mrrSum += 1.0 / float64(firstRank)
		}
		prec3Sum += float64(hitsIn3) / 3.0
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	avgRouted := float64(totalRoutedTokens) / float64(maxInt(len(ds.Cases), 1))
	savings := 0.0
	if baselineTokens > 0 {
		savings = 100.0 * (1.0 - avgRouted/float64(baselineTokens))
	}
	abstAcc := 0.0
	fpr := 0.0
	if negCount > 0 {
		abstAcc = float64(negCorrect) / float64(negCount)
		fpr = float64(negCount-negCorrect) / float64(negCount)
	}

	return StrategyResult{
		Strategy:        string(mode),
		PositiveCases:   posCount,
		NegativeCases:   negCount,
		RecallAt1:       ratio(hit1, posCount),
		RecallAt3:       ratio(hit3, posCount),
		RecallAt5:       ratio(hit5, posCount),
		MRR:             mrrSum / float64(maxInt(posCount, 1)),
		PrecisionAt3:    prec3Sum / float64(maxInt(posCount, 1)),
		AbstentionAcc:   abstAcc,
		FalsePosRate:    fpr,
		BaselineTokens:  baselineTokens,
		AvgRoutedTokens: avgRouted,
		TokenSavingsPct: savings,
		P50Micros:       percentile(latencies, 50),
		P95Micros:       percentile(latencies, 95),
		P99Micros:       percentile(latencies, 99),
		MissedPositives: missed,
		FalsePositives:  falsePos,
	}, nil
}

// RenderMarkdown formats an evaluation report as a Markdown comparison table plus error analysis.
func RenderMarkdown(rep Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Eval Report: %s (%d skills)\n\n", rep.DatasetName, rep.SkillCount)
	b.WriteString("| Strategy | Recall@1 | Recall@3 | Recall@5 | MRR | Abstain Acc | False Pos | Avg Tokens | Savings | p95 (µs) |\n")
	b.WriteString("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, r := range rep.Results {
		fmt.Fprintf(&b, "| `%s` | %.1f%% | %.1f%% | %.1f%% | %.3f | %.1f%% | %.1f%% | %.0f | %.1f%% | %d |\n",
			r.Strategy,
			r.RecallAt1*100,
			r.RecallAt3*100,
			r.RecallAt5*100,
			r.MRR,
			r.AbstentionAcc*100,
			r.FalsePosRate*100,
			r.AvgRoutedTokens,
			r.TokenSavingsPct,
			r.P95Micros,
		)
	}

	for _, r := range rep.Results {
		if r.Strategy != "hybrid" {
			continue
		}
		if len(r.MissedPositives) > 0 {
			b.WriteString("\n## Hybrid Missed Positives (Not in Top 3)\n\n")
			for _, f := range r.MissedPositives {
				fmt.Fprintf(&b, "- `%s`: %q | expected=%v | got=%v (top=%.3f)\n", f.ID, f.Query, f.Expected, f.Got, f.TopScore)
			}
		}
		if len(r.FalsePositives) > 0 {
			b.WriteString("\n## Hybrid False Positives (Failed to Abstain)\n\n")
			for _, f := range r.FalsePositives {
				fmt.Fprintf(&b, "- `%s`: %q | got=%v (top=%.3f)\n", f.ID, f.Query, f.Got, f.TopScore)
			}
		}
	}
	return b.String()
}

func ratio(num, den int) float64 {
	if den <= 0 {
		return 0
	}
	return float64(num) / float64(den)
}

func percentile(sorted []int64, p int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := (len(sorted) - 1) * p / 100
	return sorted[idx]
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
