package metaskill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/th2zz/skillpick/internal/skill"
)

func TestInstallAndTokenBudget(t *testing.T) {
	dir := t.TempDir()
	dest, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	sk, err := skill.ParseBytes(dest, raw, 0, int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if sk.Name != "skillpick" || sk.Level1Tokens > 60 {
		t.Fatalf("unexpected meta-skill metadata: name=%s l1=%d", sk.Name, sk.Level1Tokens)
	}
	if filepath.Base(filepath.Dir(dest)) != "skillpick" || !strings.Contains(string(raw), "search_skills") {
		t.Fatalf("unexpected meta-skill content at %s", dest)
	}
}
