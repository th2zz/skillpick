package context

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDetectRepoSignals(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname='x'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(dir, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "build.gradle.kts"), []byte("plugins {}"), 0o644); err != nil {
		t.Fatal(err)
	}

	sig := Detect(dir, []string{"custom-tag"})
	for _, want := range []string{"rust", "cargo", "android", "kotlin", "custom-tag"} {
		if !slices.Contains(sig.Tags, want) {
			t.Fatalf("expected signal %q in %v", want, sig.Tags)
		}
	}
}
