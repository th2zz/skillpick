package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/router"
	"github.com/th2zz/skillpick/internal/skill"
)

func TestMCPStdioRoundTripAndProvenance(t *testing.T) {
	dir := t.TempDir()
	skDir := filepath.Join(dir, "k8s-debug")
	refDir := filepath.Join(skDir, "references")
	if err := os.MkdirAll(refDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(refDir, "pods.md"), []byte("kubectl describe pod"), 0o644); err != nil {
		t.Fatal(err)
	}
	skPath := filepath.Join(skDir, "SKILL.md")
	if err := os.WriteFile(skPath, []byte("---\nname: k8s-debug\ndescription: Debug Kubernetes.\n---\n# K8s\nRun kubectl logs.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := router.New([]skill.Skill{
		{
			Name:         "k8s-debug",
			Description:  "Debug Kubernetes pod crash loops and networking.",
			Body:         "Run kubectl logs and inspect events.",
			Scope:        "project",
			Source:       "project-config",
			Dir:          skDir,
			Path:         skPath,
			Resources:    []string{"references/pods.md"},
			Level1Tokens: 50,
		},
	}, index.DefaultConfig())

	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_skills","arguments":{"query":"kubernetes pod crash"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"load_skill","arguments":{"name":"k8s-debug","resource":"references/pods.md"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"load_skill","arguments":{"path":"` + filepath.ToSlash(skPath) + `"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"load_skill","arguments":{"name":"k8s-debug","resource":"../../etc/passwd"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	srv := &Server{Router: r, Version: "0.1.1"}
	if err := srv.Serve(context.Background(), strings.NewReader(reqs), &out); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 responses (notification skipped), got %d:\n%s", len(lines), out.String())
	}

	var searchResp, loadResResp, loadPathResp, errResp map[string]any
	_ = json.Unmarshal([]byte(lines[2]), &searchResp)
	_ = json.Unmarshal([]byte(lines[3]), &loadResResp)
	_ = json.Unmarshal([]byte(lines[4]), &loadPathResp)
	_ = json.Unmarshal([]byte(lines[5]), &errResp)

	searchText := searchResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(searchText, "k8s-debug") || !strings.Contains(searchText, "scope=project") || !strings.Contains(searchText, "source=project-config") {
		t.Fatalf("expected k8s-debug + provenance in search response: %s", searchText)
	}
	loadResText := loadResResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if loadResText != "kubectl describe pod" {
		t.Fatalf("unexpected resource content: %q", loadResText)
	}
	loadPathText := loadPathResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(loadPathText, "Run kubectl logs") {
		t.Fatalf("expected load_skill by path to return body: %q", loadPathText)
	}
	if isErr, _ := errResp["result"].(map[string]any)["isError"].(bool); !isErr {
		t.Fatalf("expected isError=true for traversal attempt: %v", errResp)
	}
}

func TestMCPLoadsShadowedSkillByExactPath(t *testing.T) {
	winner := skill.Skill{
		Name:         "deploy",
		Description:  "Project deploy checklist.",
		Body:         "WINNER_BODY",
		Scope:        "project",
		Source:       "project-config",
		Dir:          "/tmp/proj/deploy",
		Path:         "/tmp/proj/deploy/SKILL.md",
		Level1Tokens: 30,
	}
	shadowed := skill.Skill{
		Name:         "deploy",
		Description:  "User deploy checklist.",
		Body:         "SHADOWED_BODY",
		Scope:        "user",
		Source:       "user-config",
		Dir:          "/tmp/user/deploy",
		Path:         "/tmp/user/deploy/SKILL.md",
		Level1Tokens: 30,
	}

	r := router.New([]skill.Skill{winner}, index.DefaultConfig())
	r.RegisterShadowed([]skill.Skill{shadowed})

	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_skills","arguments":{"query":"deploy checklist"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"load_skill","arguments":{"name":"deploy"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"load_skill","arguments":{"path":"/tmp/user/deploy/SKILL.md"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	srv := &Server{Router: r, Version: "0.1.2"}
	if err := srv.Serve(context.Background(), strings.NewReader(reqs), &out); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 responses, got %d:\n%s", len(lines), out.String())
	}

	var searchResp, winnerResp, shadowedResp map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &searchResp)
	_ = json.Unmarshal([]byte(lines[1]), &winnerResp)
	_ = json.Unmarshal([]byte(lines[2]), &shadowedResp)

	searchText := searchResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(searchText, "Found 1 matching skill(s)") || strings.Contains(searchText, "/tmp/user/deploy") {
		t.Fatalf("expected only winner in search output:\n%s", searchText)
	}
	winnerText := winnerResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(winnerText, "WINNER_BODY") {
		t.Fatalf("expected WINNER_BODY for name lookup, got:\n%s", winnerText)
	}
	shadowedText := shadowedResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(shadowedText, "SHADOWED_BODY") {
		t.Fatalf("expected SHADOWED_BODY for exact path lookup, got:\n%s", shadowedText)
	}
}
