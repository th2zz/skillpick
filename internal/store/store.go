// Package store discovers, confines, deduplicates, and caches skills across registered filesystem roots.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/th2zz/skillpick/internal/skill"
)

const cacheVersion = 3

// RootSpec describes a configured root directory alongside trust and provenance metadata.
type RootSpec struct {
	Path                       string `json:"path"`
	Source                     string `json:"source,omitempty"`
	Scope                      string `json:"scope,omitempty"`
	AllowExternalSkillSymlinks bool   `json:"allow_external_skill_symlinks,omitempty"`
}

// ShadowedSkill records a lower-precedence skill copy overridden by an earlier root's same-name skill.
type ShadowedSkill struct {
	Name        string      `json:"name"`
	Path        string      `json:"path"`
	Scope       string      `json:"scope,omitempty"`
	Source      string      `json:"source,omitempty"`
	WinnerPath  string      `json:"winner_path"`
	WinnerScope string      `json:"winner_scope,omitempty"`
	Skill       skill.Skill `json:"-"`
}

// SkippedSymlink records an out-of-bounds symlink skipped during confined discovery.
type SkippedSymlink struct {
	Path   string `json:"path"`
	Target string `json:"target"`
	Root   string `json:"root"`
}

// Diagnostics reports shadowed skill names and skipped symlinks observed during discovery.
type Diagnostics struct {
	Shadowed []ShadowedSkill  `json:"shadowed,omitempty"`
	Skipped  []SkippedSymlink `json:"skipped,omitempty"`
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
	display                    string
	realPath                   string
	source                     string
	scope                      string
	allowExternalSkillSymlinks bool
}

type discoveredFile struct {
	absPath       string
	realPath      string
	skillBoundary string
	root          resolvedRoot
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

// Discover walks the configured roots and returns precedence-deduplicated skills sorted by name.
func Discover(opts Options) ([]skill.Skill, error) {
	skills, _, err := DiscoverWithDiagnostics(opts)
	return skills, err
}

// DiscoverWithDiagnostics walks registered roots with trust-scoped symlink confinement,
// applies first-root precedence for duplicate names, and reports shadowed skills and skipped symlinks.
func DiscoverWithDiagnostics(opts Options) ([]skill.Skill, Diagnostics, error) {
	var diag Diagnostics
	specs := opts.RootSpecs
	if len(specs) == 0 {
		roots := opts.Roots
		if len(roots) == 0 {
			home, _ := os.UserHomeDir()
			cwd, _ := os.Getwd()
			for _, r := range DefaultRoots() {
				scope := "user"
				allowExt := true
				if cwd != "" && isWithinAnyRoot(r, []string{cwd}) {
					scope = "project"
					allowExt = false
				} else if home != "" && !isWithinAnyRoot(r, []string{home}) {
					allowExt = false
				}
				specs = append(specs, RootSpec{
					Path:                       r,
					Source:                     "standard",
					Scope:                      scope,
					AllowExternalSkillSymlinks: allowExt,
				})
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
		rootKeyParts = append(rootKeyParts, fmt.Sprintf("%s|%s|%s|%t", absRoot, sp.Source, sp.Scope, sp.AllowExternalSkillSymlinks))

		info, err := os.Stat(absRoot)
		if err != nil || !info.IsDir() {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(absRoot)
		if err != nil {
			continue
		}
		activeRoots = append(activeRoots, resolvedRoot{
			display:                    absRoot,
			realPath:                   realRoot,
			source:                     sp.Source,
			scope:                      sp.Scope,
			allowExternalSkillSymlinks: sp.AllowExternalSkillSymlinks,
		})
		allowedRoots = append(allowedRoots, realRoot)
	}

	var files []discoveredFile
	seenRealPaths := make(map[string]struct{})
	for _, rt := range activeRoots {
		found, skipped := walkRootForSkills(rt, maxDepth, allowedRoots)
		diag.Skipped = append(diag.Skipped, skipped...)
		for _, f := range found {
			if _, exists := seenRealPaths[f.realPath]; exists {
				continue
			}
			seenRealPaths[f.realPath] = struct{}{}
			files = append(files, discoveredFile{
				absPath:       f.absPath,
				realPath:      f.realPath,
				skillBoundary: f.skillBoundary,
				root:          rt,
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

	byName := make(map[string]skill.Skill)
	cacheMiss := false
	for _, f := range files {
		if !isWithinSkillOrAllowed(f.realPath, f.skillBoundary, allowedRoots) {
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

		if winner, exists := byName[parsed.Name]; exists {
			diag.Shadowed = append(diag.Shadowed, ShadowedSkill{
				Name:        parsed.Name,
				Path:        parsed.Path,
				Scope:       parsed.Scope,
				Source:      parsed.Source,
				WinnerPath:  winner.Path,
				WinnerScope: winner.Scope,
				Skill:       parsed,
			})
			continue
		}
		byName[parsed.Name] = parsed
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
			Version: cacheVersion,
			RootKey: rootKey,
			Skills:  result,
		})
	}
	return result, diag, nil
}

type walkedFile struct {
	absPath       string
	realPath      string
	skillBoundary string
}

func walkRootForSkills(rt resolvedRoot, maxDepth int, allowedRoots []string) ([]walkedFile, []SkippedSymlink) {
	var found []walkedFile
	var skipped []SkippedSymlink
	visitedDirs := make(map[string]struct{})

	var visit func(dir string, depth int, skillBoundary string)
	visit = func(dir string, depth int, skillBoundary string) {
		if depth > maxDepth {
			return
		}
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil || !isWithinSkillOrAllowed(realDir, skillBoundary, allowedRoots) {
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
		type nextDir struct {
			path          string
			skillBoundary string
		}
		var subdirs []nextDir
		for _, entry := range entries {
			name := entry.Name()
			if name == "SKILL.md" {
				cand := filepath.Join(dir, name)
				realFile, err := filepath.EvalSymlinks(cand)
				if err != nil {
					continue
				}
				if !isWithinSkillOrAllowed(realFile, skillBoundary, allowedRoots) {
					if entry.Type()&fs.ModeSymlink != 0 {
						skipped = append(skipped, SkippedSymlink{
							Path:   cand,
							Target: realFile,
							Root:   rt.display,
						})
					}
					continue
				}
				if info, err := os.Stat(realFile); err == nil && !info.IsDir() {
					absFile, absErr := filepath.Abs(cand)
					if absErr != nil {
						absFile = filepath.Clean(cand)
					}
					found = append(found, walkedFile{
						absPath:       absFile,
						realPath:      realFile,
						skillBoundary: skillBoundary,
					})
					return
				}
				continue
			}
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "references" || name == "assets" || name == "scripts" {
				continue
			}
			full := filepath.Join(dir, name)
			if entry.IsDir() {
				subdirs = append(subdirs, nextDir{path: full, skillBoundary: skillBoundary})
				continue
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				targetInfo, err := os.Stat(full)
				if err != nil || !targetInfo.IsDir() {
					continue
				}
				realTarget, err := filepath.EvalSymlinks(full)
				if err != nil {
					continue
				}
				if isWithinSkillOrAllowed(realTarget, skillBoundary, allowedRoots) {
					subdirs = append(subdirs, nextDir{path: full, skillBoundary: skillBoundary})
					continue
				}
				// User-home standard roots allow 1st-level symlinked skill folders into user dotfiles/vaults,
				// while keeping the inside of each linked skill confined to realTarget.
				if depth == 0 && rt.allowExternalSkillSymlinks {
					subdirs = append(subdirs, nextDir{path: full, skillBoundary: realTarget})
					continue
				}
				skipped = append(skipped, SkippedSymlink{
					Path:   full,
					Target: realTarget,
					Root:   rt.display,
				})
			}
		}
		sort.Slice(subdirs, func(i, j int) bool {
			return subdirs[i].path < subdirs[j].path
		})
		for _, sub := range subdirs {
			visit(sub.path, depth+1, sub.skillBoundary)
		}
	}

	visit(rt.display, 0, "")
	return found, skipped
}

func isWithinSkillOrAllowed(resolvedPath, skillBoundary string, allowedRoots []string) bool {
	if skillBoundary != "" && isWithinAnyRoot(resolvedPath, []string{skillBoundary}) {
		return true
	}
	return isWithinAnyRoot(resolvedPath, allowedRoots)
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
