// Package skill parses SKILL.md definitions and safely loads Level-2 and Level-3 skill content.
package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Skill represents a parsed Agent Skill directory backed by SKILL.md.
type Skill struct {
	ID              string            `json:"id,omitempty"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Keywords        []string          `json:"keywords,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	Headings        []string          `json:"headings,omitempty"`
	Body            string            `json:"-"`
	RawFrontmatter  string            `json:"-"`
	Dir             string            `json:"dir"`
	Path            string            `json:"path"`
	Root            string            `json:"root,omitempty"`
	Scope           string            `json:"scope,omitempty"`
	Source          string            `json:"source,omitempty"`
	Resources       []string          `json:"resources,omitempty"`
	Level1Tokens    int               `json:"level1_tokens"`
	Level2Tokens    int               `json:"level2_tokens"`
	ModTimeUnixNano int64             `json:"mtime_unix_nano"`
	FileSize        int64             `json:"file_size"`
}

var ErrPathEscape = errors.New("resource path escapes skill directory")

// AssignIDs assigns deterministic, unique IDs across skills while keeping unique names unchanged.
func AssignIDs(skills []Skill) {
	byName := make(map[string][]int, len(skills))
	for i := range skills {
		byName[skills[i].Name] = append(byName[skills[i].Name], i)
	}

	used := make(map[string]struct{}, len(skills))
	for name, idxs := range byName {
		if len(idxs) == 1 {
			id := name
			if _, exists := used[id]; !exists {
				skills[idxs[0]].ID = id
				used[id] = struct{}{}
				continue
			}
		}

		scopesDistinct := len(idxs) > 1
		scopeSet := make(map[string]struct{}, len(idxs))
		for _, idx := range idxs {
			sc := strings.TrimSpace(skills[idx].Scope)
			if sc == "" {
				scopesDistinct = false
				break
			}
			if _, ok := scopeSet[sc]; ok {
				scopesDistinct = false
				break
			}
			scopeSet[sc] = struct{}{}
		}

		for _, idx := range idxs {
			sk := &skills[idx]
			var candidate string
			if scopesDistinct {
				candidate = sk.Name + "@" + sk.Scope
			} else {
				candidate = disambiguatedLocationID(*sk)
			}
			if _, exists := used[candidate]; exists || candidate == "" {
				suffix := shortHash(sk.Path + "|" + sk.Root + "|" + sk.Scope + "|" + sk.Source)
				base := candidate
				if base == "" {
					base = sk.Name
				}
				candidate = base + "#" + suffix
				for n := 2; ; n++ {
					if _, dup := used[candidate]; !dup {
						break
					}
					candidate = fmt.Sprintf("%s#%s-%d", base, suffix, n)
				}
			}
			sk.ID = candidate
			used[candidate] = struct{}{}
		}
	}
}

func disambiguatedLocationID(sk Skill) string {
	loc := ""
	if sk.Root != "" && sk.Dir != "" {
		rootClean := filepath.Clean(sk.Root)
		rootBase := filepath.Base(rootClean)
		rel, err := filepath.Rel(rootClean, filepath.Clean(sk.Dir))
		if err == nil && !strings.HasPrefix(rel, "..") {
			relSlash := filepath.ToSlash(rel)
			if relSlash == "." || relSlash == sk.Name {
				loc = rootBase
			} else {
				trimmed := strings.TrimSuffix(relSlash, "/"+sk.Name)
				if trimmed == "" || trimmed == "." {
					loc = rootBase
				} else {
					loc = rootBase + "/" + trimmed
				}
			}
		}
	}
	if loc == "" && sk.Dir != "" {
		parent := filepath.Base(filepath.Dir(filepath.Clean(sk.Dir)))
		base := filepath.Base(filepath.Clean(sk.Dir))
		if base == sk.Name && parent != "." && parent != string(filepath.Separator) {
			loc = parent
		} else if parent != "." && parent != string(filepath.Separator) {
			loc = parent + "/" + base
		} else {
			loc = base
		}
	}
	if sk.Scope != "" && loc != "" {
		return sk.Name + "@" + sk.Scope + ":" + loc
	}
	if loc != "" {
		return sk.Name + "@" + loc
	}
	return sk.Name
}

func shortHash(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:3])
}

// ParseFile reads and parses a SKILL.md file from disk.
func ParseFile(skillMDPath string) (Skill, error) {
	absPath, err := filepath.Abs(skillMDPath)
	if err != nil {
		return Skill{}, err
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return Skill{}, err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return Skill{}, err
	}
	return ParseBytes(absPath, raw, info.ModTime().UnixNano(), info.Size())
}

// ParseBytes parses raw SKILL.md content with its filesystem metadata.
func ParseBytes(skillMDPath string, raw []byte, mtimeNano, fileSize int64) (Skill, error) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	fm, body := splitFrontmatter(text)
	metaFields, keywords, nestedMeta := parseFrontmatter(fm)

	dir := filepath.Dir(skillMDPath)
	name := strings.TrimSpace(metaFields["name"])
	if name == "" {
		name = filepath.Base(dir)
	}
	desc := strings.TrimSpace(metaFields["description"])
	headings := extractHeadings(body)
	resources := discoverResources(dir)

	return Skill{
		Name:            name,
		Description:     desc,
		Keywords:        keywords,
		Metadata:        nestedMeta,
		Headings:        headings,
		Body:            strings.TrimSpace(body),
		RawFrontmatter:  fm,
		Dir:             dir,
		Path:            skillMDPath,
		Resources:       resources,
		Level1Tokens:    EstimateTokens(fm),
		Level2Tokens:    EstimateTokens(body),
		ModTimeUnixNano: mtimeNano,
		FileSize:        fileSize,
	}, nil
}

// EstimateTokens approximates token count at 4 UTF-8 bytes per token.
func EstimateTokens(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	tokens := (len(trimmed) + 3) / 4
	if tokens < 1 {
		return 1
	}
	return tokens
}

// LoadBody returns the Level-2 body of SKILL.md.
func LoadBody(s Skill) (string, error) {
	if s.Body != "" {
		return s.Body, nil
	}
	raw, err := os.ReadFile(s.Path)
	if err != nil {
		return "", err
	}
	_, body := splitFrontmatter(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	return strings.TrimSpace(body), nil
}

// LoadResource reads a Level-3 file relative to s.Dir after resolving symlinks and verifying containment.
func LoadResource(s Skill, relPath string) (string, error) {
	cleanRel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relPath)))
	if cleanRel == "" || cleanRel == "." || filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
		return "", fmt.Errorf("%w: %q", ErrPathEscape, relPath)
	}

	rootResolved, err := filepath.EvalSymlinks(s.Dir)
	if err != nil {
		rootResolved, err = filepath.Abs(s.Dir)
		if err != nil {
			return "", err
		}
	}

	candidate := filepath.Join(rootResolved, cleanRel)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}

	prefix := rootResolved
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if resolved != rootResolved && !strings.HasPrefix(resolved, prefix) {
		return "", fmt.Errorf("%w: %q", ErrPathEscape, relPath)
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("resource path is a directory: %q", relPath)
	}

	raw, err := os.ReadFile(resolved)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func splitFrontmatter(text string) (string, string) {
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "--- ") && text != "---" {
		return "", text
	}
	firstNL := strings.IndexByte(text, '\n')
	if firstNL < 0 {
		return "", text
	}
	rest := text[firstNL+1:]
	lines := strings.Split(rest, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			fm := strings.Join(lines[:i], "\n")
			body := strings.Join(lines[i+1:], "\n")
			return fm, body
		}
	}
	return "", text
}

func parseFrontmatter(fm string) (map[string]string, []string, map[string]string) {
	fields := make(map[string]string)
	nestedMeta := make(map[string]string)
	var keywords []string

	if strings.TrimSpace(fm) == "" {
		return fields, keywords, nestedMeta
	}

	lines := strings.Split(fm, "\n")
	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			i++
			continue
		}
		if leadingSpaces(line) > 0 {
			i++
			continue
		}

		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			i++
			continue
		}
		key := strings.TrimSpace(line[:colon])
		valPart := strings.TrimSpace(line[colon+1:])

		switch valPart {
		case ">", ">-", "|", "|-":
			fold := strings.HasPrefix(valPart, ">")
			var block []string
			i++
			for i < len(lines) {
				next := lines[i]
				if strings.TrimSpace(next) == "" {
					block = append(block, "")
					i++
					continue
				}
				if leadingSpaces(next) == 0 {
					break
				}
				block = append(block, strings.TrimSpace(next))
				i++
			}
			if fold {
				fields[key] = strings.TrimSpace(strings.Join(block, " "))
			} else {
				fields[key] = strings.TrimSpace(strings.Join(block, "\n"))
			}
			continue
		case "":
			i++
			for i < len(lines) {
				next := lines[i]
				nt := strings.TrimSpace(next)
				if nt == "" {
					i++
					continue
				}
				if leadingSpaces(next) == 0 {
					break
				}
				if strings.HasPrefix(nt, "- ") {
					item := unquoteYAML(strings.TrimSpace(nt[2:]))
					if key == "keywords" || key == "tags" || key == "triggers" {
						keywords = append(keywords, item)
					}
				} else if subColon := strings.IndexByte(nt, ':'); subColon > 0 {
					sk := strings.TrimSpace(nt[:subColon])
					sv := unquoteYAML(strings.TrimSpace(nt[subColon+1:]))
					if key == "metadata" {
						nestedMeta[sk] = sv
					}
				}
				i++
			}
			continue
		default:
			if strings.HasPrefix(valPart, "[") && strings.HasSuffix(valPart, "]") {
				inner := valPart[1 : len(valPart)-1]
				for _, part := range strings.Split(inner, ",") {
					item := unquoteYAML(strings.TrimSpace(part))
					if item != "" && (key == "keywords" || key == "tags" || key == "triggers") {
						keywords = append(keywords, item)
					}
				}
			} else {
				fields[key] = unquoteYAML(valPart)
			}
			i++
		}
	}

	if len(nestedMeta) == 0 {
		nestedMeta = nil
	}
	return fields, keywords, nestedMeta
}

func unquoteYAML(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func leadingSpaces(s string) int {
	n := 0
	for n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		n++
	}
	return n
}

func extractHeadings(body string) []string {
	var headings []string
	inCode := false
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		if strings.HasPrefix(t, "#") {
			text := strings.TrimSpace(strings.TrimLeft(t, "#"))
			if text != "" {
				headings = append(headings, text)
			}
		}
	}
	return headings
}

func discoverResources(dir string) []string {
	var resources []string
	for _, sub := range []string{"references", "scripts", "assets"} {
		subDir := filepath.Join(dir, sub)
		info, err := os.Stat(subDir)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(subDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && path != subDir {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err == nil {
				resources = append(resources, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	sort.Strings(resources)
	return resources
}
