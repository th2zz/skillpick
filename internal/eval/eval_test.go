package eval

import (
	"context"
	"strings"
	"testing"

	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/skill"
)

func TestEvalAblationAndMarkdown(t *testing.T) {
	skills := []skill.Skill{
		{Name: "rust-style", Description: "Rust ownership and safety patterns.", Level1Tokens: 200},
		{Name: "react-perf", Description: "Optimize React rendering and hooks.", Level1Tokens: 200},
		{Name: "sql-index", Description: "Database index tuning and queries.", Level1Tokens: 200},
	}
	ds := Dataset{
		Name: "unit-eval",
		Cases: []Case{
			{ID: "p1", Query: "check rust ownership", Expected: []string{"rust-style"}},
			{ID: "p2", Query: "optimize react hooks", Expected: []string{"react-perf"}},
			{ID: "n1", Query: "good morning", Negative: true},
		},
	}
	rep, err := Run(context.Background(), skills, ds, index.DefaultConfig(), []index.Mode{index.ModeBM25Desc, index.ModeHybrid}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Results) != 3 {
		t.Fatalf("expected baseline + 2 modes, got %d", len(rep.Results))
	}
	hyb := rep.Results[2]
	if hyb.RecallAt1 != 1.0 || hyb.AbstentionAcc != 1.0 {
		t.Fatalf("expected 100%% accuracy on trivial unit eval, got %+v", hyb)
	}
	md := RenderMarkdown(rep)
	if !strings.Contains(md, "all_skills_baseline") || !strings.Contains(md, "hybrid") {
		t.Fatalf("unexpected markdown:\n%s", md)
	}
}
