package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLISearchLoadDoctorAndOSSHygiene(t *testing.T) {
	dir := t.TempDir()
	skDir := filepath.Join(dir, "go-testing")
	if err := os.MkdirAll(skDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skDir, "SKILL.md"), []byte("---\nname: go-testing\ndescription: Write Go table-driven tests and race benchmarks.\n---\n# Go Testing\nUse go test -race ./...\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if rc := Run(context.Background(), []string{"search", "--roots", dir, "table-driven go test"}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("search failed (%d): %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "go-testing") {
		t.Fatalf("unexpected search output: %s", out.String())
	}

	out.Reset()
	if rc := Run(context.Background(), []string{"load", "--roots", dir, "go-testing"}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("load failed (%d): %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "go test -race") {
		t.Fatalf("unexpected load output: %s", out.String())
	}

	out.Reset()
	if rc := Run(context.Background(), []string{"doctor", "--roots", dir}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("doctor failed (%d): %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "[flag,") || !strings.Contains(out.String(), "Discovered skills: 1") {
		t.Fatalf("unexpected doctor output: %s", out.String())
	}
}

func TestCLISetupSnippetsReadOnly(t *testing.T) {
	for _, h := range []string{"claude", "cursor", "antigravity"} {
		for _, mode := range []string{"mcp", "hook"} {
			var out, errOut bytes.Buffer
			if rc := Run(context.Background(), []string{"setup", "--harness", h, "--mode", mode}, nil, &out, &errOut); rc != 0 {
				t.Fatalf("setup %s/%s failed (%d): %s", h, mode, rc, errOut.String())
			}
			txt := out.String()
			if !strings.Contains(txt, "Paste this into") || !strings.Contains(txt, "What this does:") {
				t.Fatalf("expected clear onboarding guidance for %s/%s, got: %s", h, mode, txt)
			}
			idx := strings.IndexByte(txt, '{')
			if idx < 0 {
				t.Fatalf("expected JSON snippet for %s/%s, got: %s", h, mode, txt)
			}
			var parsed map[string]any
			if err := json.NewDecoder(strings.NewReader(txt[idx:])).Decode(&parsed); err != nil {
				t.Fatalf("invalid JSON from setup %s/%s: %v\n%s", h, mode, err, txt[idx:])
			}
			if mode == "mcp" && (!strings.Contains(txt, "search_skills") || strings.Contains(txt, "[skillpick] prompt hint")) {
				t.Fatalf("expected MCP-mode AGENTS.md rule for %s/mcp, got:\n%s", h, txt)
			}
			if mode == "hook" && (!strings.Contains(txt, "[skillpick] prompt hint") || !strings.Contains(txt, "skillpick search")) {
				t.Fatalf("expected hook-mode AGENTS.md rule for %s/hook, got:\n%s", h, txt)
			}
		}
	}

	var out, errOut bytes.Buffer
	if rc := Run(context.Background(), []string{"setup", "--harness", "codex", "--mode", "mcp", "--roots", "/tmp/skills"}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("setup codex/mcp failed (%d): %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "[mcp_servers.skillpick]") || !strings.Contains(out.String(), `--roots","/tmp/skills"`) {
		t.Fatalf("unexpected codex mcp snippet: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if rc := Run(context.Background(), []string{"setup", "--harness", "codex", "--mode", "hook"}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("setup codex/hook failed (%d): %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "UserPromptSubmit") {
		t.Fatalf("unexpected codex hook snippet: %s", out.String())
	}

	if rc := Run(context.Background(), []string{"setup", "--harness", "unknown"}, nil, &out, &errOut); rc != 2 {
		t.Fatalf("expected exit 2 on invalid harness, got %d", rc)
	}
	if rc := Run(context.Background(), []string{"setup", "--harness", "claude", "--mode", "bad"}, nil, &out, &errOut); rc != 2 {
		t.Fatalf("expected exit 2 on invalid mode, got %d", rc)
	}
}

func TestCLIInitAndEnvRoots(t *testing.T) {
	home := t.TempDir()
	xdg := filepath.Join(home, ".xdg")
	work := t.TempDir()
	vault := filepath.Join(home, "my-vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	stdDir := filepath.Join(home, ".agents", "skills")
	if err := os.MkdirAll(stdDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("SKILLPICK_ROOTS", "")
	t.Chdir(work)

	var out, errOut bytes.Buffer
	if rc := Run(context.Background(), []string{"init", "--roots", vault}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("init failed (%d): %s", rc, errOut.String())
	}
	cfgPath := filepath.Join(xdg, "skillpick", "config.json")
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected config file at %s: %v", cfgPath, err)
	}

	out.Reset()
	if rc := Run(context.Background(), []string{"doctor"}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("doctor after init failed (%d): %s", rc, errOut.String())
	}
	docOut := out.String()
	if !strings.Contains(docOut, "[user-config,") || strings.Contains(docOut, "[standard") {
		t.Fatalf("expected only [user-config] active after init --roots, got: %s", docOut)
	}

	// SKILLPICK_ROOTS env overrides user-config cleanly.
	t.Setenv("SKILLPICK_ROOTS", stdDir)
	out.Reset()
	if rc := Run(context.Background(), []string{"doctor"}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("doctor with SKILLPICK_ROOTS failed (%d): %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "[env,") {
		t.Fatalf("expected [env] source in doctor output, got: %s", out.String())
	}
}

func TestCLIInterspersedFlagsAndDuplicateNameDisambiguation(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()

	writeSkill := func(root, name, desc, body, resBody string) {
		skDir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(skDir, "references"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skDir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: "+desc+"\n---\n# "+name+"\n"+body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if resBody != "" {
			if err := os.WriteFile(filepath.Join(skDir, "references", "guide.md"), []byte(resBody), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	writeSkill(root1, "go-testing", "Write Go table-driven tests cleanly.", "ROOT1_GO_BODY", "ROOT1_GUIDE")
	writeSkill(root1, "deploy", "Project deploy checklist for canary rollouts.", "DEPLOY_COPY_1", "")
	writeSkill(root2, "deploy", "Shared release checklist for production clusters.", "DEPLOY_COPY_2", "")

	// Flags AFTER query and mixed with query tokens.
	var out, errOut bytes.Buffer
	if rc := Run(context.Background(), []string{"search", "table-driven", "--roots", root1, "go test", "--limit", "2", "--json"}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("interspersed search failed (%d): %s", rc, errOut.String())
	}
	var res map[string]any
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("expected JSON search output: %v\n%s", err, out.String())
	}
	if gotQ, _ := res["query"].(string); gotQ != "table-driven go test" {
		t.Fatalf("expected joined query %q, got %q", "table-driven go test", gotQ)
	}
	matches := res["matches"].([]any)
	if len(matches) != 1 || matches[0].(map[string]any)["skill"].(map[string]any)["name"] != "go-testing" {
		t.Fatalf("unexpected interspersed search matches: %v", res)
	}

	// Flags AFTER skill name on load.
	out.Reset()
	errOut.Reset()
	if rc := Run(context.Background(), []string{"load", "go-testing", "--resource", "references/guide.md", "--roots", root1}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("interspersed load failed (%d): %s", rc, errOut.String())
	}
	if out.String() != "ROOT1_GUIDE" {
		t.Fatalf("unexpected interspersed load content: %q", out.String())
	}

	// Duplicate skill name: earlier root wins cleanly, load works without retry errors, and doctor reports shadowed + skipped symlinks.
	out.Reset()
	errOut.Reset()
	rootsArg := root1 + "," + root2
	if rc := Run(context.Background(), []string{"search", "deploy checklist", "--roots", rootsArg}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("duplicate search failed (%d): %s", rc, errOut.String())
	}
	searchOut := out.String()
	if !strings.Contains(searchOut, "Matched 1 skill(s)") || !strings.Contains(searchOut, "Project deploy checklist") {
		t.Fatalf("expected root1 deploy to win cleanly once, got:\n%s", searchOut)
	}

	out.Reset()
	errOut.Reset()
	if rc := Run(context.Background(), []string{"load", "deploy", "--roots", rootsArg}, nil, &out, &errOut); rc != 0 {
		t.Fatalf("load by winning name failed (%d): %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "DEPLOY_COPY_1") {
		t.Fatalf("expected DEPLOY_COPY_1, got: %s", out.String())
	}

	// Exact path loads the shadowed copy directly even with both --roots active.
	out.Reset()
	errOut.Reset()
	shadowedPath := filepath.Join(root2, "deploy", "SKILL.md")
	if rc := Run(context.Background(), []string{"load", shadowedPath, "--roots", rootsArg}, nil, &out, &errOut); rc != 0 || !strings.Contains(out.String(), "DEPLOY_COPY_2") {
		t.Fatalf("expected shadowed load by exact path with combined roots to return DEPLOY_COPY_2, got rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}

	// Doctor surfaces shadowed skill and skipped external symlink transparently.
	outside := t.TempDir()
	writeSkill(outside, "ext-skill", "External secret skill", "EXT", "")
	if err := os.Symlink(filepath.Join(outside, "ext-skill"), filepath.Join(root1, "ext-link")); err == nil {
		out.Reset()
		errOut.Reset()
		if rc := Run(context.Background(), []string{"doctor", "--roots", rootsArg}, nil, &out, &errOut); rc != 0 {
			t.Fatalf("doctor failed (%d): %s", rc, errOut.String())
		}
		docOut := out.String()
		if !strings.Contains(docOut, "Shadowed skills: 1") || !strings.Contains(docOut, "Skipped out-of-bounds symlinks: 1") {
			t.Fatalf("expected shadowed and skipped counts in doctor:\n%s", docOut)
		}
	}
}

func TestOSSHygieneNoPersonalIdentifiersOrSecrets(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{
		"tz" + "34",
		"/home/" + "tz" + "34",
		"/Us" + "ers/",
		"per" + "ch-project",
		"per" + "ch/",
		"agent-loadout-" + "config",
	}
	for _, envKey := range []string{"TYPESAFE_API_KEY", "GITHUB_PERSONAL_ACCESS_TOKEN", "DEEPSEEK_API_KEY"} {
		if val := os.Getenv(envKey); len(val) >= 8 {
			forbidden = append(forbidden, val)
		}
	}

	err = filepath.WalkDir(repoRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "__pycache__" || d.Name() == "site" {
				return filepath.SkipDir
			}
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(raw)
		for _, tok := range forbidden {
			if strings.Contains(text, tok) {
				t.Errorf("OSS hygiene violation: %s contains %q", path, tok)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
