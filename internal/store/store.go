// Package store discovers, confines, deduplicates, and caches skills across registered filesystem roots.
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

const cacheVersion = 2

// RootSpec describes a configured root directory alongside optional provenance metadata.
type RootSpec struct {
	Path   string `json:"path"`
	Source string `json:"source,omitempty"`
	Scope  string `json:"scope,omitempty"`
}

// Options configures skill discovery and optional disk caching.
type Options struct {
	Roots     []string
	RootSpecs []RootSpec
	CacheFile string
	MaxDepth  int
	UseCache  bool
}

type cachePayload struct {
	Version int           `json:"version"`
	RootKey string        `json:"root_key"`
	Skills  []skill.Skill `json:"skills"`
}

type resolvedRoot struct {
	display  string
	realPath string
	source   string
	scope    string
}

type discoveredFile struct {
	absPath  string
	realPath string
	root     resolvedRoot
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

// Discover walks the registered roots, confines symlink targets to those roots,
// preserves distinct same-name skills with unique IDs, and caches parsed results.
func Discover(opts Options) ([]skill.Skill, error) {
	specs := opts.RootSpecs
	if len(specs) == 0 {
		roots := opts.Roots
		if len(roots) == 0 {
			for _, r := range DefaultRoots() {
				specs = append(specs, RootSpec{Path: r, Source: "standard", Scope: "user"})
			}
		} else {
			for _, r := range roots {
				specs = append(specs, RootSpec{Path: r})
			}
		}
	}

	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 4
	}

	activeRoots := make([]resolvedRoot, 0, len(specs))
	allowedRoots := make([]string, 0, len(specs))
	rootKeyParts := make([]string, 0, len(specs))

	for _, sp := range specs {
		expanded := ExpandUser(sp.Path)
		absRoot, err := filepath.Abs(expanded)
		if err != nil {
			absRoot = filepath.Clean(expanded)
		}
		rootKeyParts = append(rootKeyParts, absRoot+"|"+sp.Source+"|"+sp.Scope)

		info, err := os.Stat(absRoot)
		if err != nil || !info.IsDir() {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(absRoot)
		if err != nil {
			continue
		}
		activeRoots = append(activeRoots, resolvedRoot{
			display:  absRoot,
			realPath: realRoot,
			source:   sp.Source,
			scope:    sp.Scope,
		})
		allowedRoots = append(allowedRoots, realRoot)
	}

	var files []discoveredFile
	seenRealPaths := make(map[string]struct{})
	for _, rt := range activeRoots {
		found := walkRootForSkills(rt.display, maxDepth, allowedRoots)
		for _, f := range found {
			if _, exists := seenRealPaths[f.realPath]; exists {
				continue
			}
			seenRealPaths[f.realPath] = struct{}{}
			files = append(files, discoveredFile{
				absPath:  f.absPath,
				realPath: f.realPath,
				root:     rt,
			})
		}
	}

	rootKey := strings.Join(rootKeyParts, ";")
	cachedByPath := make(map[string]skill.Skill)
	cachePath := opts.CacheFile
	if opts.UseCache && cachePath == "" && len(rootKeyParts) > 0 {
		cachePath = DefaultCachePath(rootKeyParts)
	}
	if opts.UseCache && cachePath != "" {
		if payload, err := readCache(cachePath); err == nil && payload.Version == cacheVersion && payload.RootKey == rootKey {
			for _, sk := range payload.Skills {
				cachedByPath[sk.Path] = sk
			}
		}
	}

	result := make([]skill.Skill, 0, len(files))
	cacheMiss := false
	for _, f := range files {
		if !isWithinAnyRoot(f.realPath, allowedRoots) {
			continue
		}
		info, err := os.Stat(f.realPath)
		if err != nil || info.IsDir() {
			continue
		}

		var parsed skill.Skill
		if cached, ok := cachedByPath[f.absPath]; ok && cached.ModTimeUnixNano == info.ModTime().UnixNano() && cached.FileSize == info.Size() {
			if body, err := skill.LoadBody(cached); err == nil {
				cached.Body = body
			}
			parsed = cached
		} else {
			cacheMiss = true
			sk, err := skill.ParseFile(f.absPath)
			if err != nil {
				continue
			}
			parsed = sk
		}
		parsed.Root = f.root.display
		parsed.Source = f.root.source
		parsed.Scope = f.root.scope
		result = append(result, parsed)
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		if result[i].Scope != result[j].Scope {
			return result[i].Scope < result[j].Scope
		}
		if result[i].Root != result[j].Root {
			return result[i].Root < result[j].Root
		}
		return result[i].Path < result[j].Path
	})
	skill.AssignIDs(result)

	if opts.UseCache && cachePath != "" && (cacheMiss || len(cachedByPath) != len(result)) {
		_ = writeCache(cachePath, cachePayload{
			Version: cacheVersion,
			RootKey: rootKey,
			Skills:  result,
		})
	}
	return result, nil
}

type walkedFile struct {
	absPath  string
	realPath string
}

func walkRootForSkills(root string, maxDepth int, allowedRoots []string) []walkedFile {
	var found []walkedFile
	visitedDirs := make(map[string]struct{})

	var visit func(dir string, depth int)
	visit = func(dir string, depth int) {
		if depth > maxDepth {
			return
		}
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil || !isWithinAnyRoot(realDir, allowedRoots) {
			return
		}
		if _, seen := visitedDirs[realDir]; seen {
			return
		}
		visitedDirs[realDir] = struct{}{}

		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var subdirs []string
		for _, entry := range entries {
			name := entry.Name()
			if name == "SKILL.md" {
				cand := filepath.Join(dir, name)
				realFile, err := filepath.EvalSymlinks(cand)
				if err != nil || !isWithinAnyRoot(realFile, allowedRoots) {
					continue
				}
				if info, err := os.Stat(realFile); err == nil && !info.IsDir() {
					absFile, absErr := filepath.Abs(cand)
					if absErr != nil {
						absFile = filepath.Clean(cand)
					}
					found = append(found, walkedFile{absPath: absFile, realPath: realFile})
					return
				}
				continue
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
	return found
}

func isWithinAnyRoot(resolvedPath string, allowedRoots []string) bool {
	clean := filepath.Clean(resolvedPath)
	for _, root := range allowedRoots {
		cleanRoot := filepath.Clean(root)
		if clean == cleanRoot {
			return true
		}
		prefix := cleanRoot
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if strings.HasPrefix(clean, prefix) {
			return true
		}
	}
	return false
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
