// Package store discovers, deduplicates, and caches skills across filesystem roots.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/th2zz/skillpick/internal/skill"
)

// Options configures skill discovery and optional disk caching.
type Options struct {
	Roots     []string
	CacheFile string
	MaxDepth  int
	UseCache  bool
}

type cachePayload struct {
	Version int           `json:"version"`
	RootKey string        `json:"root_key"`
	Skills  []skill.Skill `json:"skills"`
}

// StandardRootCandidates returns the ordered open and skillpick-owned standard skill directories.
// It never scans vendor-private agent folders or reads third-party harness configs.
func StandardRootCandidates(cwd, home string) []string {
	var candidates []string
	if strings.TrimSpace(cwd) != "" {
		candidates = append(candidates, filepath.Join(cwd, ".agents", "skills"))
	}
	if strings.TrimSpace(home) != "" {
		candidates = append(candidates,
			filepath.Join(home, ".agents", "skills"),
			filepath.Join(home, ".skillpick", "skills"),
		)
	}
	return candidates
}

// DefaultRoots returns existing standard skill directories on disk.
func DefaultRoots() []string {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	candidates := StandardRootCandidates(cwd, home)

	seen := make(map[string]struct{}, len(candidates))
	var existing []string
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if _, ok := seen[abs]; ok {
			continue
		}
		seen[abs] = struct{}{}
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			existing = append(existing, abs)
		}
	}
	return existing
}

// DefaultCachePath returns a user cache file path scoped to the given roots.
func DefaultCachePath(roots []string) string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	h := sha256.Sum256([]byte(strings.Join(roots, "|")))
	key := hex.EncodeToString(h[:8])
	return filepath.Join(dir, "skillpick", "index-"+key+".json")
}

// Discover walks the configured roots and returns deduplicated skills sorted by name.
func Discover(opts Options) ([]skill.Skill, error) {
	roots := opts.Roots
	if len(roots) == 0 {
		roots = DefaultRoots()
	}
	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 4
	}

	var skillMDs []string
	for _, rawRoot := range roots {
		root := ExpandUser(rawRoot)
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		found := walkRootForSkills(root, maxDepth)
		skillMDs = append(skillMDs, found...)
	}

	cachedByPath := make(map[string]skill.Skill)
	cachePath := opts.CacheFile
	if opts.UseCache && cachePath == "" && len(roots) > 0 {
		cachePath = DefaultCachePath(roots)
	}
	rootKey := strings.Join(roots, "|")
	if opts.UseCache && cachePath != "" {
		if payload, err := readCache(cachePath); err == nil && payload.RootKey == rootKey {
			for _, sk := range payload.Skills {
				cachedByPath[sk.Path] = sk
			}
		}
	}

	byName := make(map[string]skill.Skill)
	cacheMiss := false
	for _, path := range skillMDs {
		absPath, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		info, err := os.Stat(absPath)
		if err != nil {
			continue
		}
		var parsed skill.Skill
		if cached, ok := cachedByPath[absPath]; ok && cached.ModTimeUnixNano == info.ModTime().UnixNano() && cached.FileSize == info.Size() {
			if body, err := skill.LoadBody(cached); err == nil {
				cached.Body = body
			}
			parsed = cached
		} else {
			cacheMiss = true
			sk, err := skill.ParseFile(absPath)
			if err != nil {
				continue
			}
			parsed = sk
		}
		if _, exists := byName[parsed.Name]; !exists {
			byName[parsed.Name] = parsed
		}
	}

	result := make([]skill.Skill, 0, len(byName))
	for _, sk := range byName {
		result = append(result, sk)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})

	if opts.UseCache && cachePath != "" && (cacheMiss || len(cachedByPath) != len(result)) {
		_ = writeCache(cachePath, cachePayload{
			Version: 1,
			RootKey: rootKey,
			Skills:  result,
		})
	}
	return result, nil
}

func walkRootForSkills(root string, maxDepth int) []string {
	var paths []string
	var visit func(dir string, depth int)
	visit = func(dir string, depth int) {
		if depth > maxDepth {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var subdirs []string
		for _, entry := range entries {
			name := entry.Name()
			if name == "SKILL.md" && !entry.IsDir() {
				paths = append(paths, filepath.Join(dir, name))
				return
			}
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "references" || name == "assets" || name == "scripts" {
				continue
			}
			full := filepath.Join(dir, name)
			if entry.IsDir() {
				subdirs = append(subdirs, full)
				continue
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				if targetInfo, err := os.Stat(full); err == nil && targetInfo.IsDir() {
					subdirs = append(subdirs, full)
				}
			}
		}
		sort.Strings(subdirs)
		for _, sub := range subdirs {
			visit(sub, depth+1)
		}
	}
	visit(root, 0)
	return paths
}

// ExpandUser expands a leading "~" or "~/" path prefix against the current user's home directory.
func ExpandUser(p string) string {
	return ExpandUserWithHome(p, "")
}

// ExpandUserWithHome expands a leading "~" or "~/" prefix using homeDir (or os.UserHomeDir when empty).
func ExpandUserWithHome(p, homeDir string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home := homeDir
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		if home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func readCache(path string) (cachePayload, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return cachePayload{}, err
	}
	var payload cachePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return cachePayload{}, err
	}
	return payload, nil
}

func writeCache(path string, payload cachePayload) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
