package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/router"
	"github.com/th2zz/skillpick/internal/skill"
)

func TestHookAdapters(t *testing.T) {
	r := router.New([]skill.Skill{
		{
			Name:         "playwright-e2e",
			Description:  "Write and debug Playwright browser end-to-end tests.",
			Scope:        "project",
			Source:       "project-config",
			Path:         "/tmp/skills/playwright-e2e/SKILL.md",
			Level1Tokens: 40,
		},
	}, index.DefaultConfig())

	for _, tc := range []struct {
		harness Harness
		input   string
		check   func(t *testing.T, out map[string]any)
	}{
		{
			harness: HarnessClaude,
			input:   `{"prompt":"fix failing playwright test"}`,
			check: func(t *testing.T, out map[string]any) {
				hs := out["hookSpecificOutput"].(map[string]any)
				if !strings.Contains(hs["additionalContext"].(string), "playwright-e2e") {
					t.Fatalf("missing skill in claude context: %v", hs)
				}
			},
		},
		{
			harness: HarnessAntigravity,
			input:   `{"lastUserInput":"fix failing playwright test"}`,
			check: func(t *testing.T, out map[string]any) {
				steps := out["injectSteps"].([]any)
				if len(steps) != 1 {
					t.Fatalf("expected 1 injectStep, got %v", steps)
				}
			},
		},
		{
			harness: HarnessCursor,
			input:   `{"prompt":"hello there"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["continue"] != true || out["additionalContext"] != nil {
					t.Fatalf("expected clean cursor abstain noop, got %v", out)
				}
			},
		},
		{
			harness: HarnessCodex,
			input:   `{invalid-json`,
			check: func(t *testing.T, out map[string]any) {
				if len(out) != 0 {
					t.Fatalf("expected empty noop on malformed json, got %v", out)
				}
			},
		},
	} {
		var buf bytes.Buffer
		if err := Run(context.Background(), tc.harness, r, 3, strings.NewReader(tc.input), &buf); err != nil {
			t.Fatalf("%s failed: %v", tc.harness, err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
			t.Fatalf("%s invalid JSON output %q: %v", tc.harness, buf.String(), err)
		}
		tc.check(t, parsed)
	}
}
