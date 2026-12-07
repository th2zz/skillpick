// Package hook implements trailing-turn skill injection adapters for coding agent harnesses.
package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/th2zz/skillpick/internal/router"
)

// Harness identifies a supported prompt-hook host.
type Harness string

const (
	HarnessClaude      Harness = "claude"
	HarnessCodex       Harness = "codex"
	HarnessAntigravity Harness = "antigravity"
	HarnessCursor      Harness = "cursor"
)

type hookInput struct {
	Prompt        string `json:"prompt"`
	UserPrompt    string `json:"user_prompt"`
	LastUserInput string `json:"lastUserInput"`
	CWD           string `json:"cwd"`
}

// Run reads a harness hook payload from in, routes matching skills, and writes harness-native JSON to out.
func Run(ctx context.Context, harness Harness, r *router.Router, limit int, in io.Reader, out io.Writer) error {
	raw, err := io.ReadAll(in)
	if err != nil {
		return writeNoop(harness, out)
	}
	var payload hookInput
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return writeNoop(harness, out)
		}
	}

	prompt := strings.TrimSpace(firstNonEmpty(payload.Prompt, payload.UserPrompt, payload.LastUserInput))
	if prompt == "" {
		return writeNoop(harness, out)
	}

	res, err := r.Route(ctx, router.Request{
		Query: prompt,
		CWD:   payload.CWD,
		Limit: limit,
	})
	if err != nil || res.Abstained || len(res.Matches) == 0 {
		return writeNoop(harness, out)
	}

	contextNote := formatContext(res)
	var resp any
	switch harness {
	case HarnessClaude, HarnessCodex:
		resp = map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":     "UserPromptSubmit",
				"additionalContext": contextNote,
			},
		}
	case HarnessAntigravity:
		resp = map[string]any{
			"injectSteps": []map[string]any{
				{"systemMessage": map[string]any{"systemMessage": contextNote}},
			},
			"terminationBehavior": "",
		}
	case HarnessCursor:
		resp = map[string]any{
			"continue":          true,
			"additionalContext": contextNote,
		}
	default:
		return fmt.Errorf("unsupported harness: %s", harness)
	}

	return json.NewEncoder(out).Encode(resp)
}

func writeNoop(harness Harness, out io.Writer) error {
	switch harness {
	case HarnessCursor:
		_, err := io.WriteString(out, "{\"continue\":true}\n")
		return err
	case HarnessClaude, HarnessCodex, HarnessAntigravity:
		_, err := io.WriteString(out, "{}\n")
		return err
	default:
		return fmt.Errorf("unsupported harness: %s", harness)
	}
}

func formatContext(res router.Result) string {
	var b strings.Builder
	b.WriteString("[skillpick] Relevant local skills for this prompt:\n")
	for _, m := range res.Matches {
		sk := m.Skill
		var meta []string
		if sk.ID != "" && sk.ID != sk.Name {
			meta = append(meta, "id="+sk.ID)
		}
		meta = append(meta, fmt.Sprintf("score=%.2f", m.Score))
		if sk.Scope != "" {
			meta = append(meta, "scope="+sk.Scope)
		}
		if sk.Source != "" {
			meta = append(meta, "source="+sk.Source)
		}
		if sk.Path != "" {
			meta = append(meta, "path="+sk.Path)
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", sk.Name, strings.Join(meta, ", "), sk.Description)
	}
	b.WriteString("Read the matching SKILL.md (or call load_skill with the id/path when multiple copies share a name) before acting if applicable.")
	return b.String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
