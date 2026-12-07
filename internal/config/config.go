// Package config resolves skillpick root directories and thresholds without reading third-party agent configs.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/th2zz/skillpick/internal/store"
)

const ProjectConfigFilename = ".skillpick.json"

// FileConfig represents user (.config/skillpick/config.json) or project (.skillpick.json) settings.
type FileConfig struct {
	Roots                []string `json:"roots,omitempty"`
	IncludeStandardRoots *bool    `json:"include_standard_roots,omitempty"`
	MinScore             float64  `json:"min_score,omitempty"`
}

// ResolvedRoot describes one resolved skill directory and its precedence source.
type ResolvedRoot struct {
	Path   string `json:"path"`
	Source string `json:"source"`
	Scope  string `json:"scope,omitempty"`
	Exists bool   `json:"exists"`
}

// Resolved holds the merged root list, threshold, and inspected skillpick config locations.
type Resolved struct {
	Roots              []ResolvedRoot `json:"roots"`
	MinScore           float64        `json:"min_score,omitempty"`
	UserConfigPath     string         `json:"user_config_path,omitempty"`
	UserConfigFound    bool           `json:"user_config_found"`
	ProjectConfigPath  string         `json:"project_config_path,omitempty"`
	ProjectConfigFound bool           `json:"project_config_found"`
}

// RootPaths returns all resolved root directory paths in precedence order.
func (r Resolved) RootPaths() []string {
	paths := make([]string, 0, len(r.Roots))
	for _, root := range r.Roots {
		paths = append(paths, root.Path)
	}
	return paths
}

// ResolveOptions configures deterministic discovery resolution.
type ResolveOptions struct {
	FlagRoots      []string
	EnvRoots       string
	CWD            string
	HomeDir        string
	UserConfigPath string
	MinScoreFlag   float64
}

// DefaultUserConfigPath returns the owned user-level config path for skillpick.
func DefaultUserConfigPath(home string) string {
	if strings.TrimSpace(home) == "" {
		if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
			return filepath.Join(xdg, "skillpick", "config.json")
		}
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		home = h
	}
	return filepath.Join(home, ".config", "skillpick", "config.json")
}

// ParseEnvRoots parses SKILLPICK_ROOTS separated by the OS path list separator or commas.
func ParseEnvRoots(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	split := strings.FieldsFunc(raw, func(r rune) bool {
		return r == os.PathListSeparator || r == ','
	})
	var roots []string
	for _, part := range split {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			roots = append(roots, trimmed)
		}
	}
	return roots
}

// Resolve applies strict precedence: --roots flag > SKILLPICK_ROOTS > project/user config > standard roots.
func Resolve(opts ResolveOptions) (Resolved, error) {
	home := strings.TrimSpace(opts.HomeDir)
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	cwd := strings.TrimSpace(opts.CWD)
	if cwd == "" {
		cwd, _ = os.Getwd()
	}

	userCfgPath := strings.TrimSpace(opts.UserConfigPath)
	if userCfgPath == "" {
		userCfgPath = DefaultUserConfigPath(opts.HomeDir)
	} else {
		userCfgPath = resolvePath(userCfgPath, cwd, home)
	}
	var projectCfgPath string
	if cwd != "" {
		projectCfgPath = filepath.Join(cwd, ProjectConfigFilename)
	}

	res := Resolved{
		UserConfigPath:    userCfgPath,
		ProjectConfigPath: projectCfgPath,
	}

	var userCfg FileConfig
	var projectCfg FileConfig
	var err error

	if userCfgPath != "" {
		userCfg, res.UserConfigFound, err = readOptionalConfig(userCfgPath)
		if err != nil {
			return Resolved{}, fmt.Errorf("user config %s: %w", userCfgPath, err)
		}
	}
	if projectCfgPath != "" {
		projectCfg, res.ProjectConfigFound, err = readOptionalConfig(projectCfgPath)
		if err != nil {
			return Resolved{}, fmt.Errorf("project config %s: %w", projectCfgPath, err)
		}
	}

	if opts.MinScoreFlag > 0 {
		res.MinScore = opts.MinScoreFlag
	} else if projectCfg.MinScore > 0 {
		res.MinScore = projectCfg.MinScore
	} else if userCfg.MinScore > 0 {
		res.MinScore = userCfg.MinScore
	}

	seen := make(map[string]struct{})
	addRoot := func(rawPath, source string, requireExists bool) {
		abs := resolvePath(rawPath, cwd, home)
		if abs == "" {
			return
		}
		if _, ok := seen[abs]; ok {
			return
		}
		info, statErr := os.Stat(abs)
		exists := statErr == nil && info.IsDir()
		if requireExists && !exists {
			return
		}
		seen[abs] = struct{}{}
		res.Roots = append(res.Roots, ResolvedRoot{
			Path:   abs,
			Source: source,
			Scope:  inferScope(abs, source, cwd),
			Exists: exists,
		})
	}

	if len(opts.FlagRoots) > 0 {
		for _, r := range opts.FlagRoots {
			addRoot(r, "flag", false)
		}
		return res, nil
	}

	if envRoots := ParseEnvRoots(opts.EnvRoots); len(envRoots) > 0 {
		for _, r := range envRoots {
			addRoot(r, "env", false)
		}
		return res, nil
	}

	hasConfiguredRoots := len(projectCfg.Roots) > 0 || len(userCfg.Roots) > 0
	for _, r := range projectCfg.Roots {
		addRoot(r, "project-config", false)
	}
	for _, r := range userCfg.Roots {
		addRoot(r, "user-config", false)
	}

	var includeStd *bool
	if userCfg.IncludeStandardRoots != nil {
		includeStd = userCfg.IncludeStandardRoots
	}
	if projectCfg.IncludeStandardRoots != nil {
		includeStd = projectCfg.IncludeStandardRoots
	}

	shouldIncludeStandard := (!hasConfiguredRoots && (includeStd == nil || *includeStd)) ||
		(hasConfiguredRoots && includeStd != nil && *includeStd)
	if shouldIncludeStandard {
		for _, r := range store.StandardRootCandidates(cwd, home) {
			addRoot(r, "standard", true)
		}
	}

	return res, nil
}

// WriteFile writes cfg as formatted JSON to path unless path exists and force is false.
func WriteFile(path string, cfg FileConfig, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("config already exists at %s (pass --force to overwrite)", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return writeFormattedConfig(path, cfg)
}

// RootOverlap describes a root path relationship (covered subfolder or added parent).
type RootOverlap struct {
	Root    string `json:"root"`
	Related string `json:"related"`
}

// UpsertResult reports what UpsertFile created, merged, or skipped cleanly.
type UpsertResult struct {
	Created      bool          `json:"created"`
	Changed      bool          `json:"changed"`
	AddedRoots   []string      `json:"added_roots,omitempty"`
	SkippedExact []string      `json:"skipped_exact,omitempty"`
	SkippedSub   []RootOverlap `json:"skipped_sub,omitempty"`
	ParentNotes  []RootOverlap `json:"parent_notes,omitempty"`
	Config       FileConfig    `json:"config"`
}

type rootEntry struct {
	raw   string
	canon string
}

// UpsertFile creates or merges a config file idempotently in left-to-right PATH precedence order.
func UpsertFile(path string, incoming FileConfig, includeStdExplicit bool, cwd, home string, maxDepth int, force bool) (UpsertResult, error) {
	if strings.TrimSpace(home) == "" {
		home, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(cwd) == "" {
		cwd, _ = os.Getwd()
	}
	if maxDepth <= 0 {
		maxDepth = 4
	}

	existing, found, err := readOptionalConfig(path)
	if err != nil {
		return UpsertResult{}, err
	}

	var res UpsertResult
	var cfg FileConfig
	if !found || force {
		res.Created = !found
		res.Changed = true
		cfg.IncludeStandardRoots = incoming.IncludeStandardRoots
		cfg.MinScore = incoming.MinScore
	} else {
		cfg = existing
		if incoming.MinScore > 0 && incoming.MinScore != cfg.MinScore {
			cfg.MinScore = incoming.MinScore
			res.Changed = true
		}
		if includeStdExplicit && incoming.IncludeStandardRoots != nil {
			if cfg.IncludeStandardRoots == nil || *cfg.IncludeStandardRoots != *incoming.IncludeStandardRoots {
				v := *incoming.IncludeStandardRoots
				cfg.IncludeStandardRoots = &v
				res.Changed = true
			}
		}
	}

	entries := make([]rootEntry, 0, len(cfg.Roots)+len(incoming.Roots))
	for _, r := range cfg.Roots {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		entries = append(entries, rootEntry{
			raw:   trimmed,
			canon: canonicalizePath(trimmed, cwd, home),
		})
	}

	for _, rawIn := range incoming.Roots {
		trimmed := strings.TrimSpace(rawIn)
		if trimmed == "" {
			continue
		}
		canon := canonicalizePath(trimmed, cwd, home)

		skip := false
		for _, e := range entries {
			if e.canon == canon {
				res.SkippedExact = append(res.SkippedExact, trimmed)
				skip = true
				break
			}
			if d, ok := relativeDepth(e.canon, canon); ok && d <= maxDepth {
				res.SkippedSub = append(res.SkippedSub, RootOverlap{Root: trimmed, Related: e.raw})
				skip = true
				break
			}
		}
		if skip {
			continue
		}

		for _, e := range entries {
			if _, ok := relativeDepth(canon, e.canon); ok {
				res.ParentNotes = append(res.ParentNotes, RootOverlap{Root: trimmed, Related: e.raw})
				break
			}
		}

		entries = append(entries, rootEntry{raw: trimmed, canon: canon})
		cfg.Roots = append(cfg.Roots, trimmed)
		res.AddedRoots = append(res.AddedRoots, trimmed)
		res.Changed = true
	}

	res.Config = cfg
	if res.Created || res.Changed {
		if err := writeFormattedConfig(path, cfg); err != nil {
			return UpsertResult{}, err
		}
	}
	return res, nil
}

func writeFormattedConfig(path string, cfg FileConfig) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func canonicalizePath(raw, cwd, home string) string {
	abs := resolvePath(raw, cwd, home)
	if abs == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

func relativeDepth(parent, child string) (int, bool) {
	if parent == "" || child == "" {
		return 0, false
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return 0, false
	}
	return strings.Count(filepath.ToSlash(rel), "/") + 1, true
}

func readOptionalConfig(path string) (FileConfig, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FileConfig{}, false, nil
		}
		return FileConfig{}, false, err
	}
	var cfg FileConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return FileConfig{}, true, err
	}
	return cfg, true, nil
}

func resolvePath(raw, cwd, home string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	expanded := store.ExpandUserWithHome(trimmed, home)
	if !filepath.IsAbs(expanded) && cwd != "" {
		expanded = filepath.Join(cwd, expanded)
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return filepath.Clean(expanded)
	}
	return abs
}

func inferScope(absPath, source, cwd string) string {
	if source == "project-config" || isWithinDir(absPath, cwd) {
		return "project"
	}
	if source == "user-config" || source == "standard" {
		return "user"
	}
	return "custom"
}

func isWithinDir(path, dir string) bool {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(dir) == "" {
		return false
	}
	cleanDir, err := filepath.Abs(dir)
	if err != nil {
		cleanDir = filepath.Clean(dir)
	}
	cleanPath, err := filepath.Abs(path)
	if err != nil {
		cleanPath = filepath.Clean(path)
	}
	if cleanPath == cleanDir {
		return true
	}
	prefix := cleanDir
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(cleanPath, prefix)
}
