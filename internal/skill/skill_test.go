package skill

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseFrontmatterAndResources(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "my-skill")
	refsDir := filepath.Join(skillDir, "references")
	if err := os.MkdirAll(refsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(refsDir, "guide.md"), []byte("guide body\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	raw := `---
name: my-skill
description: >
  Manage database migrations
  and rollback safety checks.
keywords: [sql, postgres, migration]
metadata:
  version: "1.0"
---

# Overview

Run migrations safely.

## Rollback

Revert failed steps.
`
	mdPath := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(mdPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	sk, err := ParseFile(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	if sk.Name != "my-skill" {
		t.Fatalf("expected name my-skill, got %q", sk.Name)
	}
	if sk.Description != "Manage database migrations and rollback safety checks." {
		t.Fatalf("unexpected description: %q", sk.Description)
	}
	if len(sk.Keywords) != 3 || sk.Keywords[1] != "postgres" {
		t.Fatalf("unexpected keywords: %v", sk.Keywords)
	}
	if sk.Metadata["version"] != "1.0" {
		t.Fatalf("unexpected metadata: %v", sk.Metadata)
	}
	if len(sk.Headings) != 2 || sk.Headings[1] != "Rollback" {
		t.Fatalf("unexpected headings: %v", sk.Headings)
	}
	if len(sk.Resources) != 1 || sk.Resources[0] != "references/guide.md" {
		t.Fatalf("unexpected resources: %v", sk.Resources)
	}

	content, err := LoadResource(sk, "references/guide.md")
	if err != nil || content != "guide body\n" {
		t.Fatalf("LoadResource failed: content=%q err=%v", content, err)
	}
}

func TestLoadResourceBlocksPathTraversalAndSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "safe-skill")
	refsDir := filepath.Join(skillDir, "references")
	if err := os.MkdirAll(refsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(refsDir, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	sk := Skill{Name: "safe-skill", Dir: skillDir}

	for _, bad := range []string{"../secret.txt", "/etc/passwd", "references/../../secret.txt", "references/escape.txt"} {
		_, err := LoadResource(sk, bad)
		if !errors.Is(err, ErrPathEscape) {
			t.Fatalf("expected ErrPathEscape for %q, got %v", bad, err)
		}
	}
}
