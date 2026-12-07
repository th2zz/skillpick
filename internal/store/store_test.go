package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestSkill(t *testing.T, dir, name, desc string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: " + desc + "\n---\n# " + name + "\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverPrecedenceNestedPacksAndCache(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()
	cacheFile := filepath.Join(t.TempDir(), "cache.json")

	writeTestSkill(t, filepath.Join(root1, "alpha"), "alpha", "from root1")
	writeTestSkill(t, filepath.Join(root2, "alpha"), "alpha", "from root2")
	writeTestSkill(t, filepath.Join(root2, "packs", "mobile", "beta"), "beta", "nested pack skill")

	skills, err := Discover(Options{
		Roots:     []string{root1, root2},
		CacheFile: cacheFile,
		UseCache:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 2 {
		t.Fatalf("expected 2 skills, got %d", len(skills))
	}
	if skills[0].Name != "alpha" || skills[0].Description != "from root1" {
		t.Fatalf("expected root1 precedence for alpha, got %+v", skills[0])
	}
	if skills[1].Name != "beta" {
		t.Fatalf("expected beta, got %+v", skills[1])
	}

	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatalf("expected cache file to be written: %v", err)
	}
	cachedSkills, err := Discover(Options{
		Roots:     []string{root1, root2},
		CacheFile: cacheFile,
		UseCache:  true,
	})
	if err != nil || len(cachedSkills) != 2 || cachedSkills[0].Body == "" {
		t.Fatalf("cached discover failed: len=%d err=%v", len(cachedSkills), err)
	}
}

func TestStandardRootCandidatesPrivacyContract(t *testing.T) {
	candidates := StandardRootCandidates("/repo", "/home/example")
	if len(candidates) != 3 {
		t.Fatalf("expected 3 standard candidates, got %v", candidates)
	}
	want := []string{
		filepath.Join("/repo", ".agents", "skills"),
		filepath.Join("/home/example", ".agents", "skills"),
		filepath.Join("/home/example", ".skillpick", "skills"),
	}
	for i := range want {
		if candidates[i] != want[i] {
			t.Fatalf("candidate[%d] = %q, want %q", i, candidates[i], want[i])
		}
		for _, vendor := range []string{".claude", ".codex", ".gemini", ".cursor"} {
			if strings.Contains(candidates[i], vendor) {
				t.Fatalf("unexpected vendor dir %s in StandardRootCandidates", candidates[i])
			}
		}
	}
}
