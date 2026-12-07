package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func mkDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolvePrivacyDefaultsIgnoreVendorDirectories(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()

	// Create vendor-private folders that must NOT be implicitly scanned.
	mkDir(t, filepath.Join(cwd, ".claude", "skills"))
	mkDir(t, filepath.Join(home, ".claude", "skills"))
	mkDir(t, filepath.Join(home, ".codex", "skills"))
	mkDir(t, filepath.Join(home, ".gemini", "config", "skills"))
	mkDir(t, filepath.Join(home, ".cursor", "skills"))

	// Create only open/owned standard locations.
	projStd := mkDir(t, filepath.Join(cwd, ".agents", "skills"))
	homeStd := mkDir(t, filepath.Join(home, ".agents", "skills"))
	ownedStd := mkDir(t, filepath.Join(home, ".skillpick", "skills"))

	res, err := Resolve(ResolveOptions{CWD: cwd, HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Roots) != 3 {
		t.Fatalf("expected 3 standard roots, got %+v", res.Roots)
	}
	want := []string{projStd, homeStd, ownedStd}
	for i, w := range want {
		if res.Roots[i].Path != w || res.Roots[i].Source != "standard" || !res.Roots[i].Exists {
			t.Fatalf("root[%d] = %+v, want path=%s source=standard exists=true", i, res.Roots[i], w)
		}
	}
	for _, r := range res.Roots {
		for _, forbidden := range []string{".claude", ".codex", ".gemini", ".cursor"} {
			if strings.Contains(r.Path, forbidden) {
				t.Fatalf("privacy violation: standard discovery returned %s", r.Path)
			}
		}
	}
}

func TestResolvePrecedenceFlagEnvProjectUserAndStandard(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	stdDir := mkDir(t, filepath.Join(home, ".agents", "skills"))
	userVault := mkDir(t, filepath.Join(home, "user-vault"))
	projVault := mkDir(t, filepath.Join(cwd, "project-vault"))
	envVault := mkDir(t, filepath.Join(home, "env-vault"))
	flagVault := mkDir(t, filepath.Join(home, "flag-vault"))

	userCfgPath := DefaultUserConfigPath(home)
	if err := WriteFile(userCfgPath, FileConfig{
		Roots:    []string{"~/user-vault"},
		MinScore: 0.30,
	}, false); err != nil {
		t.Fatal(err)
	}

	// 1. User config without include_standard_roots excludes standard roots.
	res, err := Resolve(ResolveOptions{CWD: cwd, HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Roots) != 1 || res.Roots[0].Path != userVault || res.Roots[0].Source != "user-config" {
		t.Fatalf("unexpected user-config resolution: %+v", res.Roots)
	}
	if res.MinScore != 0.30 {
		t.Fatalf("expected min_score 0.30, got %v", res.MinScore)
	}

	// 2. Project config merges ahead of user config and can opt into standard roots.
	projCfgPath := filepath.Join(cwd, ProjectConfigFilename)
	if err := WriteFile(projCfgPath, FileConfig{
		Roots:                []string{"./project-vault", "~/user-vault"},
		IncludeStandardRoots: boolPtr(true),
		MinScore:             0.26,
	}, false); err != nil {
		t.Fatal(err)
	}
	res, err = Resolve(ResolveOptions{CWD: cwd, HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Roots) != 3 {
		t.Fatalf("expected 3 merged roots, got %+v", res.Roots)
	}
	if res.Roots[0].Path != projVault || res.Roots[0].Source != "project-config" {
		t.Fatalf("expected project-config root first, got %+v", res.Roots[0])
	}
	if res.Roots[1].Path != userVault || res.Roots[1].Source != "project-config" {
		t.Fatalf("expected project-config dedup precedence for shared root, got %+v", res.Roots[1])
	}
	if res.Roots[2].Path != stdDir || res.Roots[2].Source != "standard" {
		t.Fatalf("expected standard root appended, got %+v", res.Roots[2])
	}
	if res.MinScore != 0.26 {
		t.Fatalf("expected project min_score 0.26, got %v", res.MinScore)
	}

	// 3. Env roots override project/user/standard roots.
	res, err = Resolve(ResolveOptions{
		CWD:      cwd,
		HomeDir:  home,
		EnvRoots: envVault + ",/nonexistent-env-root",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Roots) != 2 || res.Roots[0].Source != "env" || !res.Roots[0].Exists || res.Roots[1].Exists {
		t.Fatalf("unexpected env override: %+v", res.Roots)
	}

	// 4. Flag roots override everything else and MinScoreFlag overrides config min_score.
	res, err = Resolve(ResolveOptions{
		CWD:          cwd,
		HomeDir:      home,
		EnvRoots:     envVault,
		FlagRoots:    []string{flagVault},
		MinScoreFlag: 0.40,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Roots) != 1 || res.Roots[0].Path != flagVault || res.Roots[0].Source != "flag" {
		t.Fatalf("unexpected flag override: %+v", res.Roots)
	}
	if res.MinScore != 0.40 {
		t.Fatalf("expected MinScoreFlag 0.40, got %v", res.MinScore)
	}
}

func TestResolveMalformedConfigReturnsErrorAndWriteGuard(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	cfgPath := DefaultUserConfigPath(home)
	mkDir(t, filepath.Dir(cfgPath))
	if err := os.WriteFile(cfgPath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(ResolveOptions{CWD: cwd, HomeDir: home}); err == nil {
		t.Fatalf("expected malformed config error")
	}

	if err := WriteFile(cfgPath, FileConfig{Roots: []string{"~/skills"}}, false); err == nil {
		t.Fatalf("expected WriteFile to refuse overwrite without force")
	}
	if err := WriteFile(cfgPath, FileConfig{Roots: []string{"~/skills"}}, true); err != nil {
		t.Fatalf("expected WriteFile --force to succeed: %v", err)
	}
}
