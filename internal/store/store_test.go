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

func TestDiscoverPreservesDuplicateNamesAssignsIDsAndCaches(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()
	cacheFile := filepath.Join(t.TempDir(), "cache.json")

	writeTestSkill(t, filepath.Join(root1, "alpha"), "alpha", "project copy")
	writeTestSkill(t, filepath.Join(root2, "alpha"), "alpha", "user copy")
	writeTestSkill(t, filepath.Join(root2, "packs", "mobile", "beta"), "beta", "nested pack skill")

	skills, err := Discover(Options{
		RootSpecs: []RootSpec{
			{Path: root1, Source: "project-config", Scope: "project"},
			{Path: root2, Source: "user-config", Scope: "user"},
		},
		CacheFile: cacheFile,
		UseCache:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 3 {
		t.Fatalf("expected all 3 distinct skills preserved, got %d: %+v", len(skills), skills)
	}
	if skills[0].ID != "alpha@project" || skills[0].Scope != "project" || skills[0].Source != "project-config" {
		t.Fatalf("unexpected first alpha: %+v", skills[0])
	}
	if skills[1].ID != "alpha@user" || skills[1].Scope != "user" || skills[1].Source != "user-config" {
		t.Fatalf("unexpected second alpha: %+v", skills[1])
	}
	if skills[2].ID != "beta" || skills[2].Name != "beta" {
		t.Fatalf("expected unique beta ID unchanged, got %+v", skills[2])
	}

	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatalf("expected cache file to be written: %v", err)
	}
	cachedSkills, err := Discover(Options{
		RootSpecs: []RootSpec{
			{Path: root1, Source: "project-config", Scope: "project"},
			{Path: root2, Source: "user-config", Scope: "user"},
		},
		CacheFile: cacheFile,
		UseCache:  true,
	})
	if err != nil || len(cachedSkills) != 3 || cachedSkills[0].Body == "" || cachedSkills[0].ID != "alpha@project" {
		t.Fatalf("cached discover failed: len=%d err=%v skills=%+v", len(cachedSkills), err, cachedSkills)
	}
}

func TestDiscoverConfinesSymlinksToRegisteredRoots(t *testing.T) {
	registeredA := t.TempDir()
	registeredB := t.TempDir()
	outside := t.TempDir()

	writeTestSkill(t, filepath.Join(outside, "escaped-dir"), "escaped-dir", "outside dir skill")
	writeTestSkill(t, filepath.Join(outside, "escaped-file-src"), "escaped-file", "outside file skill")
	writeTestSkill(t, filepath.Join(registeredB, "shared-skill"), "shared-skill", "shared across registered roots")

	// 1. Symlink directory pointing outside registered roots -> must be skipped.
	if err := os.Symlink(filepath.Join(outside, "escaped-dir"), filepath.Join(registeredA, "link-out")); err != nil {
		t.Skipf("symlinks unsupported in test env: %v", err)
	}
	// 2. Symlink SKILL.md pointing outside registered roots -> must be skipped.
	escapedFileDir := filepath.Join(registeredA, "link-file")
	if err := os.MkdirAll(escapedFileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "escaped-file-src", "SKILL.md"), filepath.Join(escapedFileDir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	// 3. Symlink directory inside registeredA pointing to registeredB -> allowed and deduplicated.
	if err := os.Symlink(filepath.Join(registeredB, "shared-skill"), filepath.Join(registeredA, "shared-alias")); err != nil {
		t.Fatal(err)
	}
	// 4. Symlink cycle inside registeredA -> must terminate without error.
	if err := os.Symlink(registeredA, filepath.Join(registeredA, "loop")); err != nil {
		t.Fatal(err)
	}

	skills, err := Discover(Options{
		RootSpecs: []RootSpec{
			{Path: registeredA, Source: "project-config", Scope: "project"},
			{Path: registeredB, Source: "user-config", Scope: "user"},
		},
		UseCache: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 1 || skills[0].Name != "shared-skill" {
		t.Fatalf("expected only deduplicated shared-skill, got %+v", skills)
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
