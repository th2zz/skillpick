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
