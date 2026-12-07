package cli

import (
	"bytes"
	"context"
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
	if !strings.Contains(out.String(), "Discovered skills: 1") {
		t.Fatalf("unexpected doctor output: %s", out.String())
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
			if d.Name() == ".git" {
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
