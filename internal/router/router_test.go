package router

import (
	"context"
	"testing"

	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/skill"
)

func TestRouteTokenAccounting(t *testing.T) {
	skills := []skill.Skill{
		{Name: "rust-style", Description: "Rust ownership and API guidelines.", Level1Tokens: 120},
		{Name: "react-ui", Description: "React component patterns.", Level1Tokens: 110},
		{Name: "docker-ops", Description: "Container build and compose workflows.", Level1Tokens: 130},
	}
	r := New(skills, index.DefaultConfig())
	res, err := r.Route(context.Background(), Request{Query: "fix rust ownership", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Abstained || len(res.Matches) != 1 || res.Matches[0].Skill.Name != "rust-style" {
		t.Fatalf("unexpected route result: %+v", res)
	}
	if res.BaselineTokens != 360 || res.RoutedTokens != MetaSkillTokens+120 {
		t.Fatalf("unexpected token accounting: baseline=%d routed=%d", res.BaselineTokens, res.RoutedTokens)
	}
}

func TestFindByNamePathAndDir(t *testing.T) {
	r := New([]skill.Skill{
		{
			Name:        "deploy",
			Description: "Project deploy checklist",
			Scope:       "project",
			Source:      "project-config",
			Dir:         "/tmp/proj/deploy",
			Path:        "/tmp/proj/deploy/SKILL.md",
		},
	}, index.DefaultConfig())

	for _, ref := range []string{"deploy", "/tmp/proj/deploy/SKILL.md", "/tmp/proj/deploy"} {
		sk, ok := r.Find(ref)
		if !ok || sk.Name != "deploy" {
			t.Fatalf("expected Find(%q) to succeed, got ok=%v sk=%+v", ref, ok, sk)
		}
	}
	if _, ok := r.Find("missing"); ok {
		t.Fatalf("expected missing skill not found")
	}
}

func TestRegisterShadowedLoadsByPathWithoutAffectingSearch(t *testing.T) {
	winner := skill.Skill{
		Name:         "deploy",
		Description:  "Project deploy checklist.",
		Scope:        "project",
		Dir:          "/tmp/proj/deploy",
		Path:         "/tmp/proj/deploy/SKILL.md",
		Level1Tokens: 40,
	}
	shadowed := skill.Skill{
		Name:         "deploy",
		Description:  "User deploy checklist.",
		Scope:        "user",
		Dir:          "/tmp/user/deploy",
		Path:         "/tmp/user/deploy/SKILL.md",
		Level1Tokens: 55,
	}

	r := New([]skill.Skill{winner}, index.DefaultConfig())
	r.RegisterShadowed([]skill.Skill{shadowed})

	res, err := r.Route(context.Background(), Request{Query: "deploy checklist", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Matches) != 1 || res.Matches[0].Skill.Path != winner.Path {
		t.Fatalf("expected only winner in search results, got %+v", res.Matches)
	}
	if res.BaselineTokens != 40 {
		t.Fatalf("expected baseline tokens to exclude shadowed skill (want 40, got %d)", res.BaselineTokens)
	}

	if sk, ok := r.Find("deploy"); !ok || sk.Path != winner.Path {
		t.Fatalf("expected Find(\"deploy\") to return winner, got ok=%v sk=%+v", ok, sk)
	}
	for _, ref := range []string{"/tmp/user/deploy/SKILL.md", "/tmp/user/deploy"} {
		sk, ok := r.Find(ref)
		if !ok || sk.Path != shadowed.Path {
			t.Fatalf("expected Find(%q) to return shadowed copy, got ok=%v sk=%+v", ref, ok, sk)
		}
	}
}
