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

func TestMCPStdioRoundTrip(t *testing.T) {
	dir := t.TempDir()
	skDir := filepath.Join(dir, "k8s-debug")
	refDir := filepath.Join(skDir, "references")
	if err := os.MkdirAll(refDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(refDir, "pods.md"), []byte("kubectl describe pod"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := router.New([]skill.Skill{
		{
			Name:         "k8s-debug",
			Description:  "Debug Kubernetes pod crash loops and networking.",
			Body:         "Run kubectl logs and inspect events.",
			Dir:          skDir,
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
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"load_skill","arguments":{"name":"k8s-debug","resource":"../../etc/passwd"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	srv := &Server{Router: r, Version: "0.1.0"}
	if err := srv.Serve(context.Background(), strings.NewReader(reqs), &out); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 responses (notification skipped), got %d:\n%s", len(lines), out.String())
	}

	var searchResp, loadResp, errResp map[string]any
	_ = json.Unmarshal([]byte(lines[2]), &searchResp)
	_ = json.Unmarshal([]byte(lines[3]), &loadResp)
	_ = json.Unmarshal([]byte(lines[4]), &errResp)

	searchText := searchResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(searchText, "k8s-debug") {
		t.Fatalf("expected k8s-debug in search response: %s", searchText)
	}
	loadText := loadResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if loadText != "kubectl describe pod" {
		t.Fatalf("unexpected resource content: %q", loadText)
	}
	if isErr, _ := errResp["result"].(map[string]any)["isError"].(bool); !isErr {
		t.Fatalf("expected isError=true for traversal attempt: %v", errResp)
	}
}

func TestMCPDisambiguatesDuplicateSkillNames(t *testing.T) {
	r := router.New([]skill.Skill{
		{
			Name:         "deploy",
			Description:  "Deploy staging service from project config.",
			Body:         "PROJECT DEPLOY BODY",
			Scope:        "project",
			Source:       "project-config",
			Dir:          "/tmp/proj/deploy",
			Path:         "/tmp/proj/deploy/SKILL.md",
			Root:         "/tmp/proj",
			Level1Tokens: 30,
		},
		{
			Name:         "deploy",
			Description:  "Deploy production cluster from user vault.",
			Body:         "USER DEPLOY BODY",
			Scope:        "user",
			Source:       "user-config",
			Dir:          "/tmp/user/deploy",
			Path:         "/tmp/user/deploy/SKILL.md",
			Root:         "/tmp/user",
			Level1Tokens: 30,
		},
	}, index.DefaultConfig())

	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_skills","arguments":{"query":"deploy service"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"load_skill","arguments":{"name":"deploy"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"load_skill","arguments":{"id":"deploy@project"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	srv := &Server{Router: r, Version: "0.1.0"}
	if err := srv.Serve(context.Background(), strings.NewReader(reqs), &out); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 responses, got %d:\n%s", len(lines), out.String())
	}

	var searchResp, ambigResp, idLoadResp map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &searchResp)
	_ = json.Unmarshal([]byte(lines[1]), &ambigResp)
	_ = json.Unmarshal([]byte(lines[2]), &idLoadResp)

	searchText := searchResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(searchText, "id=deploy@project") || !strings.Contains(searchText, "id=deploy@user") ||
		!strings.Contains(searchText, "scope=project") || !strings.Contains(searchText, "scope=user") {
		t.Fatalf("expected both disambiguated copies in search output:\n%s", searchText)
	}

	if isErr, _ := ambigResp["result"].(map[string]any)["isError"].(bool); !isErr {
		t.Fatalf("expected isError=true for ambiguous load_skill(name=deploy)")
	}
	ambigText := ambigResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(ambigText, "deploy@project") || !strings.Contains(ambigText, "deploy@user") {
		t.Fatalf("expected ambiguity guidance listing both IDs:\n%s", ambigText)
	}

	idLoadText := idLoadResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(idLoadText, "PROJECT DEPLOY BODY") {
		t.Fatalf("expected project deploy body when loaded by id, got:\n%s", idLoadText)
	}
}
