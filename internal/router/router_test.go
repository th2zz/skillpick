package router

import (
	"context"
	"errors"
	"strings"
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

func TestResolveByNameIDPathAndAmbiguous(t *testing.T) {
	skills := []skill.Skill{
		{
			Name:        "deploy",
			Description: "Project deploy checklist",
			Scope:       "project",
			Source:      "project-config",
			Dir:         "/tmp/proj/deploy",
			Path:        "/tmp/proj/deploy/SKILL.md",
			Root:        "/tmp/proj",
		},
		{
			Name:        "deploy",
			Description: "User deploy checklist",
			Scope:       "user",
			Source:      "user-config",
			Dir:         "/tmp/user/deploy",
			Path:        "/tmp/user/deploy/SKILL.md",
			Root:        "/tmp/user",
		},
		{
			Name:        "unique",
			Description: "Single skill",
			Dir:         "/tmp/user/unique",
			Path:        "/tmp/user/unique/SKILL.md",
		},
	}
	r := New(skills, index.DefaultConfig())

	if sk, _, err := r.Resolve("unique"); err != nil || sk.ID != "unique" {
		t.Fatalf("expected unique resolution, got %+v err=%v", sk, err)
	}

	if _, matches, err := r.Resolve("deploy"); !errors.Is(err, ErrAmbiguousSkill) || len(matches) != 2 {
		t.Fatalf("expected ErrAmbiguousSkill with 2 matches, got matches=%+v err=%v", matches, err)
	} else {
		hint := DisambiguationHint("deploy", matches)
		if !strings.Contains(hint, "deploy@project") || !strings.Contains(hint, "deploy@user") {
			t.Fatalf("expected both IDs in hint: %s", hint)
		}
	}

	if sk, _, err := r.Resolve("deploy@project"); err != nil || sk.Description != "Project deploy checklist" {
		t.Fatalf("expected resolve by ID deploy@project, got %+v err=%v", sk, err)
	}

	if sk, _, err := r.Resolve("/tmp/user/deploy/SKILL.md"); err != nil || sk.Description != "User deploy checklist" {
		t.Fatalf("expected resolve by exact path, got %+v err=%v", sk, err)
	}

	if _, _, err := r.Resolve("missing"); !errors.Is(err, ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound, got %v", err)
	}
}
