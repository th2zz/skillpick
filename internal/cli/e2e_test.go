package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestE2EOnboardingMCPAndHookFlows(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping compiled-binary e2e test in -short mode")
	}

	tmp := t.TempDir()
	binName := "skillpick"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(tmp, binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "../../cmd/skillpick")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build skillpick failed: %v\n%s", err, string(out))
	}

	home := filepath.Join(tmp, "home")
	xdg := filepath.Join(tmp, "xdg")
	work := filepath.Join(tmp, "repo")
	vaultA := filepath.Join(tmp, "vault-a")
	vaultB := filepath.Join(tmp, "vault-b")
	for _, d := range []string{home, xdg, work, vaultA, vaultB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	writeE2ESkill(t, filepath.Join(vaultA, "playwright-e2e"), "playwright-e2e", "Write Playwright browser end-to-end tests with role locators.", "Run npx playwright test.", "references/locators.md", "ROLE_LOCATOR_GUIDE")
	writeE2ESkill(t, filepath.Join(vaultA, "deploy"), "deploy", "Project deploy checklist for releases.", "DEPLOY_VAULT_A", "", "")
	writeE2ESkill(t, filepath.Join(vaultA, "packs", "sub", "nested-skill"), "nested-skill", "Nested mobile profiling workflow.", "NESTED_MOBILE_SKILL", "", "")
	shadowedSkillPath := writeE2ESkill(t, filepath.Join(vaultB, "deploy"), "deploy", "Secondary deploy checklist for legacy hosts.", "DEPLOY_VAULT_B", "", "")

	env := isolatedEnv(home, xdg, filepath.Join(tmp, "cache"))

	// 1. Idempotent, overlap-aware init -> doctor.
	stdout, stderr, err := runBin(binPath, work, env, "", "init", "--roots", vaultA)
	if err != nil || !strings.Contains(stdout, "Wrote skillpick config") {
		t.Fatalf("initial init failed: err=%v stdout=%q stderr=%q", err, stdout, stderr)
	}
	stdout, stderr, err = runBin(binPath, work, env, "", "init", "--roots", vaultA)
	if err != nil || !strings.Contains(stdout, "Config already up to date") || !strings.Contains(stdout, "Already configured") {
		t.Fatalf("idempotent re-run init failed: err=%v stdout=%q stderr=%q", err, stdout, stderr)
	}
	subVault := filepath.Join(vaultA, "packs", "sub")
	stdout, stderr, err = runBin(binPath, work, env, "", "init", "--roots", subVault)
	if err != nil || !strings.Contains(stdout, "Skipped") {
		t.Fatalf("subfolder init skip failed: err=%v stdout=%q stderr=%q", err, stdout, stderr)
	}
	stdout, stderr, err = runBin(binPath, work, env, "", "init", "--roots", vaultB)
	if err != nil || !strings.Contains(stdout, "Updated skillpick config") || !strings.Contains(stdout, "Added root") {
		t.Fatalf("sequential init merge failed: err=%v stdout=%q stderr=%q", err, stdout, stderr)
	}

	stdout, stderr, err = runBin(binPath, work, env, "", "doctor")
	if err != nil || !strings.Contains(stdout, "Discovered skills: 3") || !strings.Contains(stdout, "Shadowed skills: 1") {
		t.Fatalf("doctor check failed: err=%v stdout=%q stderr=%q", err, stdout, stderr)
	}

	// 2. Compiled CLI search (flags after query) + direct shadowed load.
	stdout, stderr, err = runBin(binPath, work, env, "", "search", "playwright e2e", "--limit", "1", "--json")
	if err != nil {
		t.Fatalf("cli search failed: err=%v stderr=%q", err, stderr)
	}
	var searchJSON map[string]any
	if err := json.Unmarshal([]byte(stdout), &searchJSON); err != nil {
		t.Fatalf("invalid search JSON: %v\n%s", err, stdout)
	}
	matches, _ := searchJSON["matches"].([]any)
	if len(matches) != 1 || matches[0].(map[string]any)["skill"].(map[string]any)["name"] != "playwright-e2e" {
		t.Fatalf("unexpected CLI e2e search matches: %v", searchJSON)
	}

	stdout, stderr, err = runBin(binPath, work, env, "", "load", shadowedSkillPath)
	if err != nil || !strings.Contains(stdout, "DEPLOY_VAULT_B") {
		t.Fatalf("shadowed exact-path CLI load failed: err=%v stdout=%q stderr=%q", err, stdout, stderr)
	}

	// 3. Setup --mode mcp -> execute actual emitted command across all 4 harnesses.
	mcpRequests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_skills","arguments":{"query":"playwright e2e"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search_skills","arguments":{"query":"hello good morning"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"load_skill","arguments":{"name":"deploy"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"load_skill","arguments":{"name":"playwright-e2e","resource":"references/locators.md"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"load_skill","arguments":{"path":` + mustJSON(shadowedSkillPath) + `}}}`,
	}, "\n") + "\n"

	for _, harnessName := range []string{"claude", "codex", "cursor", "antigravity"} {
		setupOut, setupErr, err := runBin(binPath, work, env, "", "setup", "--harness", harnessName, "--mode", "mcp")
		if err != nil {
			t.Fatalf("setup %s mcp failed: %v\n%s", harnessName, err, setupErr)
		}
		mcpArgs := extractEmittedMCPArgs(t, harnessName, setupOut)
		mcpOut, mcpErr, err := runBin(binPath, work, env, mcpRequests, mcpArgs...)
		if err != nil {
			t.Fatalf("%s mcp subprocess failed: %v\nstderr=%s", harnessName, err, mcpErr)
		}
		verifyE2EMCPTranscript(t, harnessName, mcpOut)
	}

	// 4. Setup --mode hook -> execute actual emitted hook command across all 4 harnesses.
	for _, harnessName := range []string{"claude", "codex", "cursor", "antigravity"} {
		setupOut, setupErr, err := runBin(binPath, work, env, "", "setup", "--harness", harnessName, "--mode", "hook")
		if err != nil {
			t.Fatalf("setup %s hook failed: %v\n%s", harnessName, err, setupErr)
		}
		hookArgs := extractEmittedHookArgs(t, harnessName, setupOut)

		matchInput := `{"prompt":"fix failing playwright e2e test"}`
		abstainInput := `{"prompt":"hello there"}`
		if harnessName == "antigravity" {
			matchInput = `{"lastUserInput":"fix failing playwright e2e test"}`
			abstainInput = `{"lastUserInput":"hello there"}`
		}

		matchOut, matchErr, err := runBin(binPath, work, env, matchInput, hookArgs...)
		if err != nil {
			t.Fatalf("%s hook match subprocess failed: %v\nstderr=%s", harnessName, err, matchErr)
		}
		verifyE2EHookMatch(t, harnessName, matchOut)

		abstOut, abstErr, err := runBin(binPath, work, env, abstainInput, hookArgs...)
		if err != nil {
			t.Fatalf("%s hook abstain subprocess failed: %v\nstderr=%s", harnessName, err, abstErr)
		}
		verifyE2EHookAbstain(t, harnessName, abstOut)
	}
}

func writeE2ESkill(t *testing.T, dir, name, desc, body, resRel, resBody string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	skPath := filepath.Join(dir, "SKILL.md")
	content := "---\nname: " + name + "\ndescription: " + desc + "\n---\n# " + name + "\n\n" + body + "\n"
	if err := os.WriteFile(skPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if resRel != "" {
		resPath := filepath.Join(dir, filepath.FromSlash(resRel))
		if err := os.MkdirAll(filepath.Dir(resPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(resPath, []byte(resBody), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return skPath
}

func isolatedEnv(home, xdg, cache string) []string {
	overrides := map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": xdg,
		"XDG_CACHE_HOME":  cache,
		"SKILLPICK_ROOTS": "",
	}
	var env []string
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, skip := overrides[key]; skip {
			continue
		}
		env = append(env, entry)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

func runBin(binPath, workDir string, env []string, stdin string, args ...string) (string, string, error) {
	cmd := exec.Command(binPath, args...)
	cmd.Dir = workDir
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func decodeSetupJSONBlock(t *testing.T, out string) map[string]any {
	t.Helper()
	idx := strings.IndexByte(out, '{')
	if idx < 0 {
		t.Fatalf("missing JSON block in setup output:\n%s", out)
	}
	var parsed map[string]any
	if err := json.NewDecoder(strings.NewReader(out[idx:])).Decode(&parsed); err != nil {
		t.Fatalf("failed decoding setup JSON: %v\n%s", err, out[idx:])
	}
	return parsed
}

func extractEmittedMCPArgs(t *testing.T, harnessName, setupOut string) []string {
	t.Helper()
	if harnessName == "codex" {
		for _, line := range strings.Split(setupOut, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "args = ") {
				raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "args = "))
				var args []string
				if err := json.Unmarshal([]byte(raw), &args); err != nil {
					t.Fatalf("invalid codex TOML args line %q: %v", trimmed, err)
				}
				return args
			}
		}
		t.Fatalf("missing TOML args line in codex setup output:\n%s", setupOut)
	}
	parsed := decodeSetupJSONBlock(t, setupOut)
	srv := parsed["mcpServers"].(map[string]any)["skillpick"].(map[string]any)
	if srv["command"] != "skillpick" {
		t.Fatalf("expected command skillpick, got %v", srv["command"])
	}
	rawArgs := srv["args"].([]any)
	args := make([]string, len(rawArgs))
	for i, a := range rawArgs {
		args[i] = a.(string)
	}
	return args
}

func extractEmittedHookArgs(t *testing.T, harnessName, setupOut string) []string {
	t.Helper()
	parsed := decodeSetupJSONBlock(t, setupOut)
	var cmdStr string
	switch harnessName {
	case "claude", "codex":
		hooks := parsed["hooks"].(map[string]any)["UserPromptSubmit"].([]any)
		cmdStr = hooks[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
	case "cursor":
		hooks := parsed["hooks"].(map[string]any)["beforeSubmitPrompt"].([]any)
		cmdStr = hooks[0].(map[string]any)["command"].(string)
	case "antigravity":
		hooks := parsed["PreInvocation"].([]any)
		cmdStr = hooks[0].(map[string]any)["command"].(string)
	default:
		t.Fatalf("unsupported harness %s", harnessName)
	}
	fields := strings.Fields(cmdStr)
	if len(fields) < 2 || fields[0] != "skillpick" {
		t.Fatalf("unexpected hook command %q", cmdStr)
	}
	return fields[1:]
}

func verifyE2EMCPTranscript(t *testing.T, harnessName, rawOut string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(rawOut), "\n")
	if len(lines) != 7 {
		t.Fatalf("%s mcp: expected 7 responses, got %d:\n%s", harnessName, len(lines), rawOut)
	}
	textAt := func(idx int) string {
		var resp map[string]any
		if err := json.Unmarshal([]byte(lines[idx]), &resp); err != nil {
			t.Fatalf("%s mcp line %d invalid JSON: %v", harnessName, idx, err)
		}
		res := resp["result"].(map[string]any)
		return res["content"].([]any)[0].(map[string]any)["text"].(string)
	}

	if got := textAt(2); !strings.Contains(got, "playwright-e2e") {
		t.Fatalf("%s mcp search missing playwright-e2e: %s", harnessName, got)
	}
	if got := textAt(3); !strings.Contains(got, "abstained") {
		t.Fatalf("%s mcp greet did not abstain: %s", harnessName, got)
	}
	if got := textAt(4); !strings.Contains(got, "DEPLOY_VAULT_A") {
		t.Fatalf("%s mcp winner load_skill returned wrong content: %s", harnessName, got)
	}
	if got := textAt(5); got != "ROLE_LOCATOR_GUIDE" {
		t.Fatalf("%s mcp resource load_skill got %q", harnessName, got)
	}
	if got := textAt(6); !strings.Contains(got, "DEPLOY_VAULT_B") {
		t.Fatalf("%s mcp shadowed path load_skill returned wrong content: %s", harnessName, got)
	}
}

func verifyE2EHookMatch(t *testing.T, harnessName, rawOut string) {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawOut), &parsed); err != nil {
		t.Fatalf("%s hook match invalid JSON %q: %v", harnessName, rawOut, err)
	}
	switch harnessName {
	case "claude", "codex":
		msg := parsed["hookSpecificOutput"].(map[string]any)["additionalContext"].(string)
		if !strings.Contains(msg, "playwright-e2e") || !strings.Contains(msg, "SKILL.md") {
			t.Fatalf("%s hook match missing skill info: %s", harnessName, msg)
		}
	case "cursor":
		msg, _ := parsed["additionalContext"].(string)
		if parsed["continue"] != true || !strings.Contains(msg, "playwright-e2e") {
			t.Fatalf("cursor hook match invalid: %v", parsed)
		}
	case "antigravity":
		steps := parsed["injectSteps"].([]any)
		msg := steps[0].(map[string]any)["systemMessage"].(map[string]any)["systemMessage"].(string)
		if !strings.Contains(msg, "playwright-e2e") {
			t.Fatalf("antigravity hook match invalid: %s", msg)
		}
	}
}

func verifyE2EHookAbstain(t *testing.T, harnessName, rawOut string) {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawOut), &parsed); err != nil {
		t.Fatalf("%s hook abstain invalid JSON %q: %v", harnessName, rawOut, err)
	}
	switch harnessName {
	case "cursor":
		if parsed["continue"] != true || parsed["additionalContext"] != nil {
			t.Fatalf("cursor abstain should be clean no-op, got %v", parsed)
		}
	default:
		if len(parsed) != 0 {
			t.Fatalf("%s abstain should be {}, got %v", harnessName, parsed)
		}
	}
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
