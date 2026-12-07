// Package index implements technical tokenization, BM25F, char 3-gram similarity, optional vector search, and hybrid ranking.
package index

import (
	"strings"
	"unicode"
)

var stopwords = map[string]struct{}{
	"a": {}, "afternoon": {}, "agenda": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {}, "been": {},
	"by": {}, "can": {}, "could": {}, "do": {}, "does": {}, "evening": {}, "for": {}, "from": {}, "get": {},
	"good": {}, "haiku": {}, "has": {}, "have": {}, "hello": {}, "help": {}, "hey": {}, "hi": {}, "how": {},
	"i": {}, "if": {}, "in": {}, "into": {}, "is": {}, "it": {}, "its": {}, "let": {}, "make": {}, "may": {},
	"me": {}, "mean": {}, "meaning": {}, "means": {}, "morning": {}, "my": {},
	"need": {}, "no": {}, "not": {}, "of": {}, "on": {}, "or": {}, "our": {}, "out": {},
	"please": {}, "polite": {}, "run": {}, "should": {}, "show": {}, "so": {}, "some": {}, "sorry": {}, "tell": {},
	"than": {}, "thank": {}, "thanks": {}, "that": {}, "the": {}, "their": {}, "them": {}, "then": {}, "there": {},
	"these": {}, "they": {}, "this": {}, "to": {}, "up": {}, "us": {}, "use": {}, "using": {},
	"want": {}, "was": {}, "we": {}, "what": {}, "when": {}, "where": {}, "which": {},
	"who": {}, "why": {}, "will": {}, "with": {}, "would": {}, "you": {}, "your": {},
}

var aliasMap = map[string]string{
	"ts":     "typescript",
	"js":     "javascript",
	"a11y":   "accessibility",
	"k8s":    "kubernetes",
	"e2e":    "playwright",
	"wt":     "worktree",
	"lint":   "linter",
	"perf":   "performance",
	"deps":   "dependencies",
	"auth":   "authentication",
	"cfg":    "configuration",
	"repo":   "repository",
	"repos":  "repository",
	"pkgs":   "package",
	"pkg":    "package",
	"db":     "database",
	"ui":     "interface",
	"env":    "environment",
	"docs":   "documentation",
	"doc":    "documentation",
	"prune":  "remove",
	"dead":   "unused",
	"clean":  "cleanup",
	"gh":     "github",
	"pr":     "pull",
	"ci":     "pipeline",
	"cd":     "deployment",
	"cli":    "command",
	"cmd":    "command",
	"cmds":   "command",
	"fn":     "function",
	"funcs":  "function",
	"err":    "error",
	"errs":   "error",
	"async":  "asynchronous",
	"fmt":    "format",
	"check":  "verify",
	"checks": "verify",
}

// Tokenize converts technical text into normalized lexical tokens, splitting snake_case, kebab-case, camelCase, and dot.notation.
func Tokenize(text string) []string {
	rawSegments := splitRawIdentifiers(text)
	tokens := make([]string, 0, len(rawSegments)*2)
	for _, seg := range rawSegments {
		parts := splitCamelAndDigits(seg)
		if len(parts) > 1 {
			compound := normalizeWord(strings.ToLower(seg))
			if compound != "" && !isStopword(compound) {
				tokens = append(tokens, compound)
				if exp, ok := aliasMap[compound]; ok && exp != compound {
					tokens = append(tokens, exp)
				}
			}
		}
		for _, p := range parts {
			norm := normalizeWord(strings.ToLower(p))
			if norm == "" || isStopword(norm) {
				continue
			}
			tokens = append(tokens, norm)
			if exp, ok := aliasMap[norm]; ok && exp != norm {
				tokens = append(tokens, exp)
			}
		}
	}
	return tokens
}

// UniqueTokens returns deduplicated normalized tokens in deterministic first-seen order.
func UniqueTokens(text string) []string {
	toks := Tokenize(text)
	seen := make(map[string]struct{}, len(toks))
	out := make([]string, 0, len(toks))
	for _, t := range toks {
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

// ExtractIdentifiers pulls raw lowercased compound identifiers (such as "git-worktree", "tsrs", "useEffect") for exact matching.
func ExtractIdentifiers(text string) []string {
	var out []string
	seen := make(map[string]struct{})
	var cur strings.Builder
	flush := func() {
		if cur.Len() < 2 {
			cur.Reset()
			return
		}
		s := strings.ToLower(strings.Trim(cur.String(), "-_./:"))
		cur.Reset()
		if len(s) < 2 || isStopword(s) {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func splitRawIdentifiers(text string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func splitCamelAndDigits(s string) []string {
	if s == "" {
		return nil
	}
	runes := []rune(s)
	var parts []string
	start := 0
	for i := 1; i < len(runes); i++ {
		prev := runes[i-1]
		curr := runes[i]
		isBoundary := false
		if unicode.IsLower(prev) && unicode.IsUpper(curr) {
			isBoundary = true
		} else if unicode.IsUpper(prev) && unicode.IsUpper(curr) && i+1 < len(runes) && unicode.IsLower(runes[i+1]) {
			isBoundary = true
		} else if unicode.IsLetter(prev) && unicode.IsDigit(curr) {
			isBoundary = true
		} else if unicode.IsDigit(prev) && unicode.IsLetter(curr) {
			isBoundary = true
		}
		if isBoundary {
			parts = append(parts, string(runes[start:i]))
			start = i
		}
	}
	parts = append(parts, string(runes[start:]))
	return parts
}

func normalizeWord(w string) string {
	if len(w) <= 1 {
		return ""
	}
	switch {
	case len(w) > 5 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 5 && strings.HasSuffix(w, "ing"):
		stem := w[:len(w)-3]
		if len(stem) >= 3 && stem[len(stem)-1] == stem[len(stem)-2] {
			stem = stem[:len(stem)-1]
		}
		return stem
	case len(w) > 4 && strings.HasSuffix(w, "ed"):
		return w[:len(w)-2]
	case len(w) > 4 && strings.HasSuffix(w, "es") && !strings.HasSuffix(w, "ses"):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is"):
		return w[:len(w)-1]
	default:
		return w
	}
}

func isStopword(w string) bool {
	_, ok := stopwords[w]
	return ok
}
