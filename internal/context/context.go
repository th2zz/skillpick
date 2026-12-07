// Package context detects lightweight repository stack signals from a working directory.
package context

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Signals holds deduplicated repository stack tokens derived from files and manifests.
type Signals struct {
	Tags   []string `json:"tags,omitempty"`
	Weight map[string]float64
}

type markerRule struct {
	filename string
	tags     []string
}

var markerRules = []markerRule{
	{filename: "Cargo.toml", tags: []string{"rust", "cargo"}},
	{filename: "go.mod", tags: []string{"go", "golang"}},
	{filename: "package.json", tags: []string{"javascript", "node", "frontend"}},
	{filename: "tsconfig.json", tags: []string{"typescript", "frontend"}},
	{filename: "next.config.ts", tags: []string{"nextjs", "react", "frontend"}},
	{filename: "next.config.mjs", tags: []string{"nextjs", "react", "frontend"}},
	{filename: "next.config.js", tags: []string{"nextjs", "react", "frontend"}},
	{filename: "vite.config.ts", tags: []string{"vite", "react", "frontend"}},
	{filename: "playwright.config.ts", tags: []string{"playwright", "e2e", "testing"}},
	{filename: "vitest.config.ts", tags: []string{"vitest", "testing"}},
	{filename: "build.gradle.kts", tags: []string{"android", "kotlin", "gradle", "compose"}},
	{filename: "settings.gradle.kts", tags: []string{"android", "kotlin", "gradle"}},
	{filename: "AndroidManifest.xml", tags: []string{"android", "kotlin"}},
	{filename: "pyproject.toml", tags: []string{"python"}},
	{filename: "requirements.txt", tags: []string{"python"}},
	{filename: "prek.toml", tags: []string{"prek", "hooks"}},
	{filename: ".pre-commit-config.yaml", tags: []string{"prek", "hooks"}},
	{filename: ".chainlink", tags: []string{"chainlink"}},
	{filename: "Dockerfile", tags: []string{"docker", "containers"}},
	{filename: "compose.yaml", tags: []string{"docker", "containers"}},
	{filename: "docker-compose.yml", tags: []string{"docker", "containers"}},
}

// Detect inspects cwd (root and immediate subdirectories) plus optional synthetic tags.
func Detect(cwd string, extraTags []string) Signals {
	weights := make(map[string]float64)
	addTag := func(tag string, w float64) {
		t := strings.ToLower(strings.TrimSpace(tag))
		if t == "" {
			return
		}
		if cur, ok := weights[t]; !ok || w > cur {
			weights[t] = w
		}
	}

	for _, t := range extraTags {
		addTag(t, 1.0)
	}

	if cwd != "" {
		scanDirs := []string{cwd}
		if entries, err := os.ReadDir(cwd); err == nil {
			for _, e := range entries {
				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "node_modules" {
					scanDirs = append(scanDirs, filepath.Join(cwd, e.Name()))
				}
			}
		}

		for idx, dir := range scanDirs {
			w := 1.0
			if idx > 0 {
				w = 0.8
			}
			for _, rule := range markerRules {
				if _, err := os.Stat(filepath.Join(dir, rule.filename)); err == nil {
					for _, tag := range rule.tags {
						addTag(tag, w)
					}
				}
			}
			if idx == 0 {
				detectPackageJSONDeps(filepath.Join(dir, "package.json"), addTag)
				if matches, err := filepath.Glob(filepath.Join(dir, "*.tf")); err == nil && len(matches) > 0 {
					addTag("terraform", 1.0)
				}
			}
		}
	}

	tags := make([]string, 0, len(weights))
	for k := range weights {
		tags = append(tags, k)
	}
	sort.Strings(tags)
	return Signals{Tags: tags, Weight: weights}
}

func detectPackageJSONDeps(path string, add func(string, float64)) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lower := strings.ToLower(string(raw))
	for _, needle := range []struct {
		key string
		tag string
	}{
		{`"react"`, "react"},
		{`"next"`, "nextjs"},
		{`"tailwindcss"`, "tailwind"},
		{`"@playwright/test"`, "playwright"},
		{`"vitest"`, "vitest"},
		{`"typescript"`, "typescript"},
	} {
		if strings.Contains(lower, needle.key) {
			add(needle.tag, 1.0)
		}
	}
}
