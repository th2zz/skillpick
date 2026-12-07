// Package metaskill renders and installs the compact skillpick meta-skill.
package metaskill

import (
	"os"
	"path/filepath"
)

const skillMarkdown = `---
name: skillpick
description: Search and load relevant specialized skills on demand when a task enters a domain or workflow not covered by loaded instructions.
---

# skillpick

When starting a specialized task or pivoting domains mid-session:

1. Call ` + "`search_skills`" + ` (MCP) or run ` + "`skillpick search \"<task>\"`" + ` with the repository ` + "`cwd`" + `.
2. Call ` + "`load_skill`" + ` (or read the matched ` + "`SKILL.md`" + `) for the relevant top match before acting.
3. Load nested ` + "`references/`" + ` files only when the task needs them.
`

// Render returns the meta-skill SKILL.md content.
func Render() string {
	return skillMarkdown
}

// Install writes <targetDir>/skillpick/SKILL.md.
func Install(targetDir string) (string, error) {
	dir := filepath.Join(targetDir, "skillpick")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(dest, []byte(skillMarkdown), 0o644); err != nil {
		return "", err
	}
	return dest, nil
}
