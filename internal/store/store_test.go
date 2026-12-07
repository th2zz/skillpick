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

func TestDiscoverPrecedenceWinsReportsShadowedAndCaches(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()
	cacheFile := filepath.Join(t.TempDir(), "cache.json")

	writeTestSkill(t, filepath.Join(root1, "alpha"), "alpha", "project copy")
	writeTestSkill(t, filepath.Join(root2, "alpha"), "alpha", "user copy")
	writeTestSkill(t, filepath.Join(root2, "packs", "mobile", "beta"), "beta", "nested pack skill")

	skills, diag, err := DiscoverWithDiagnostics(Options{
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
	if len(skills) != 2 {
		t.Fatalf("expected precedence-deduplicated 2 skills, got %d: %+v", len(skills), skills)
	}
	if skills[0].Name != "alpha" || skills[0].Description != "project copy" || skills[0].Scope != "project" {
		t.Fatalf("expected project alpha to win, got %+v", skills[0])
	}
	if skills[1].Name != "beta" || skills[1].Scope != "user" {
		t.Fatalf("expected beta in user scope, got %+v", skills[1])
	}
	if len(diag.Shadowed) != 1 || diag.Shadowed[0].Name != "alpha" || diag.Shadowed[0].WinnerScope != "project" {
		t.Fatalf("expected 1 shadowed alpha reported, got %+v", diag.Shadowed)
	}

	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatalf("expected cache file to be written: %v", err)
	}
	cachedSkills, _, err := DiscoverWithDiagnostics(Options{
		RootSpecs: []RootSpec{
			{Path: root1, Source: "project-config", Scope: "project"},
			{Path: root2, Source: "user-config", Scope: "user"},
		},
		CacheFile: cacheFile,
		UseCache:  true,
	})
	if err != nil || len(cachedSkills) != 2 || cachedSkills[0].Body == "" || cachedSkills[0].Description != "project copy" {
		t.Fatalf("cached discover failed: len=%d err=%v skills=%+v", len(cachedSkills), err, cachedSkills)
	}
}

func TestDiscoverTrustScopedSymlinkConfinementAndDiagnostics(t *testing.T) {
	strictProj := t.TempDir()
	userStd := t.TempDir()
	registeredUserVault := t.TempDir()
	externalDotfiles := t.TempDir()
	secretOutside := t.TempDir()

	writeTestSkill(t, filepath.Join(externalDotfiles, "my-skill"), "my-skill", "external dotfiles skill")
	writeTestSkill(t, filepath.Join(externalDotfiles, "escaped-inner-src"), "escaped-inner", "nested escape target")
	writeTestSkill(t, filepath.Join(registeredUserVault, "shared-skill"), "shared-skill", "shared across registered roots")
	writeTestSkill(t, filepath.Join(secretOutside, "secret-dir"), "secret-dir", "outside secret")

	// Strict project root:
	// 1. Symlinked dir pointing outside any registered root -> rejected + reported in Skipped.
	if err := os.Symlink(filepath.Join(secretOutside, "secret-dir"), filepath.Join(strictProj, "proj-link-out")); err != nil {
		t.Skipf("symlinks unsupported in test env: %v", err)
	}
	// 2. Symlinked SKILL.md pointing outside registered roots -> rejected + reported in Skipped.
	projFileDir := filepath.Join(strictProj, "proj-file-out")
	if err := os.MkdirAll(projFileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(secretOutside, "secret-dir", "SKILL.md"), filepath.Join(projFileDir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	// 3. Symlinked dir pointing into another registered root -> allowed and deduplicated.
	if err := os.Symlink(filepath.Join(registeredUserVault, "shared-skill"), filepath.Join(strictProj, "shared-alias")); err != nil {
		t.Fatal(err)
	}
	// 4. Symlink cycle inside strict root -> terminates safely.
	if err := os.Symlink(strictProj, filepath.Join(strictProj, "loop")); err != nil {
		t.Fatal(err)
	}

	// User standard root (AllowExternalSkillSymlinks = true):
	// 5. 1st-level symlinked skill folder -> allowed!
	if err := os.Symlink(filepath.Join(externalDotfiles, "my-skill"), filepath.Join(userStd, "my-skill")); err != nil {
		t.Fatal(err)
	}
	// 6. 1st-level symlinked folder whose inner SKILL.md escapes to a different external location -> rejected + reported!
	escapedInnerDir := filepath.Join(externalDotfiles, "bad-inner")
	if err := os.MkdirAll(escapedInnerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(externalDotfiles, "escaped-inner-src", "SKILL.md"), filepath.Join(escapedInnerDir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(escapedInnerDir, filepath.Join(userStd, "bad-inner")); err != nil {
		t.Fatal(err)
	}

	skills, diag, err := DiscoverWithDiagnostics(Options{
		RootSpecs: []RootSpec{
			{Path: strictProj, Source: "standard", Scope: "project", AllowExternalSkillSymlinks: false},
			{Path: userStd, Source: "standard", Scope: "user", AllowExternalSkillSymlinks: true},
			{Path: registeredUserVault, Source: "user-config", Scope: "user", AllowExternalSkillSymlinks: false},
		},
		UseCache: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 2 {
		t.Fatalf("expected 2 skills (my-skill and shared-skill), got %d: %+v", len(skills), skills)
	}
	if skills[0].Name != "my-skill" || skills[1].Name != "shared-skill" {
		t.Fatalf("unexpected discovered skills: %+v", skills)
	}
	if len(diag.Skipped) != 3 {
		t.Fatalf("expected 3 skipped symlinks (proj-link-out, proj-file-out/SKILL.md, bad-inner/SKILL.md), got %+v", diag.Skipped)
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
