// Package cli implements the skillpick command-line interface.
package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/th2zz/skillpick/internal/config"
	"github.com/th2zz/skillpick/internal/eval"
	"github.com/th2zz/skillpick/internal/hook"
	"github.com/th2zz/skillpick/internal/index"
	"github.com/th2zz/skillpick/internal/mcp"
	"github.com/th2zz/skillpick/internal/metaskill"
	"github.com/th2zz/skillpick/internal/router"
	"github.com/th2zz/skillpick/internal/skill"
	"github.com/th2zz/skillpick/internal/store"
)

// Version identifies the compiled skillpick release.
var Version = "0.1.2"

type stringList []string

func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

func (s *stringList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			*s = append(*s, p)
		}
	}
	return nil
}

// Run executes the CLI command specified by args.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}

	switch args[0] {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "version", "--version":
		fmt.Fprintf(stdout, "skillpick %s\n", Version)
		return 0
	case "search":
		return runSearch(ctx, args[1:], stdout, stderr)
	case "load":
		return runLoad(args[1:], stdout, stderr)
	case "setup":
		return runSetup(args[1:], stdout, stderr)
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "hook":
		return runHook(ctx, args[1:], stdin, stdout, stderr)
	case "mcp":
		return runMCP(ctx, args[1:], stdin, stdout, stderr)
	case "eval":
		return runEval(ctx, args[1:], stdout, stderr)
	case "bench":
		return runBench(ctx, args[1:], stdout, stderr)
	case "install-meta-skill":
		return runInstallMetaSkill(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `skillpick - progressive Agent Skill router and benchmark tool

Usage:
  skillpick search <query> [--roots dir1,dir2] [--cwd dir] [--limit 3] [--mode hybrid] [--json]
  skillpick load <name|path> [--resource relpath] [--roots dir1,dir2]
  skillpick setup --harness <claude|codex|cursor|antigravity> [--mode mcp|hook] [--roots dir1,dir2]
  skillpick init [--roots dir1,dir2] [--include-standard] [--project] [--force]
  skillpick doctor [--roots dir1,dir2]
  skillpick mcp [--roots dir1,dir2]
  skillpick hook --harness <claude|codex|antigravity|cursor> [--roots dir1,dir2] [--limit 3]
  skillpick eval --dataset <file.json> [--roots dir1,dir2] [--ablation] [--out-md file] [--out-json file]
  skillpick bench [--roots dir1,dir2] [--iterations 500]
  skillpick install-meta-skill --target <skills-dir>
  skillpick version`)
}

// parseFlagsInterspersed allows flags before, after, or mixed with positional arguments.
func parseFlagsInterspersed(fs *flag.FlagSet, args []string) error {
	flagArgs := make([]string, 0, len(args))
	posArgs := make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			posArgs = append(posArgs, args[i:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			posArgs = append(posArgs, arg)
			continue
		}

		name := strings.TrimLeft(arg, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			flagArgs = append(flagArgs, arg)
			continue
		}

		flagArgs = append(flagArgs, arg)
		isBool := false
		if f := fs.Lookup(name); f != nil {
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
				isBool = true
			}
		}
		if !isBool && i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}

	reordered := make([]string, 0, len(flagArgs)+len(posArgs))
	reordered = append(reordered, flagArgs...)
	reordered = append(reordered, posArgs...)
	return fs.Parse(reordered)
}

func toRootSpecs(resolved config.Resolved) []store.RootSpec {
	specs := make([]store.RootSpec, 0, len(resolved.Roots))
	for _, r := range resolved.Roots {
		specs = append(specs, store.RootSpec{
			Path:                       r.Path,
			Source:                     r.Source,
			Scope:                      r.Scope,
			AllowExternalSkillSymlinks: r.Source == "standard" && r.Scope == "user",
		})
	}
	return specs
}

func resolveConfig(flagRoots []string, cwd string, minScore float64) (config.Resolved, error) {
	if strings.TrimSpace(cwd) == "" {
		cwd, _ = os.Getwd()
	}
	return config.Resolve(config.ResolveOptions{
		FlagRoots:    flagRoots,
		EnvRoots:     os.Getenv("SKILLPICK_ROOTS"),
		CWD:          cwd,
		MinScoreFlag: minScore,
	})
}

func loadRouter(roots []string, cwd string, minScore float64, useCache bool) (*router.Router, config.Resolved, error) {
	resolved, err := resolveConfig(roots, cwd, minScore)
	if err != nil {
		return nil, config.Resolved{}, err
	}
	cfg := index.DefaultConfig()
	if resolved.MinScore > 0 {
		cfg.MinScore = resolved.MinScore
	}
	if len(resolved.Roots) == 0 {
		return router.New(nil, cfg), resolved, nil
	}
	skills, diag, err := store.DiscoverWithDiagnostics(store.Options{RootSpecs: toRootSpecs(resolved), UseCache: useCache})
	if err != nil {
		return nil, config.Resolved{}, err
	}
	r := router.New(skills, cfg)
	if len(diag.Shadowed) > 0 {
		shadowed := make([]skill.Skill, 0, len(diag.Shadowed))
		for _, sh := range diag.Shadowed {
			shadowed = append(shadowed, sh.Skill)
		}
		r.RegisterShadowed(shadowed)
	}
	return r, resolved, nil
}

func runSearch(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	cwd, _ := os.Getwd()
	fs.Var(&roots, "roots", "Skill root directories")
	cwdFlag := fs.String("cwd", cwd, "Working directory for stack detection")
	limit := fs.Int("limit", 3, "Max matches")
	mode := fs.String("mode", string(index.ModeHybrid), "Retrieval mode")
	minScore := fs.Float64("min-score", 0, "Override abstention score threshold")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		fmt.Fprintln(stderr, "search requires a query")
		return 2
	}

	r, _, err := loadRouter(roots, *cwdFlag, *minScore, true)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	res, err := r.Route(ctx, router.Request{
		Query: query,
		CWD:   *cwdFlag,
		Limit: *limit,
		Mode:  index.Mode(*mode),
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return 0
	}
	if res.Abstained || len(res.Matches) == 0 {
		fmt.Fprintf(stdout, "Abstained (no relevant skill matched above threshold; %d µs).\n", res.LatencyMicros)
		return 0
	}
	fmt.Fprintf(stdout, "Matched %d skill(s) in %d µs (baseline %d -> %d tokens):\n", len(res.Matches), res.LatencyMicros, res.BaselineTokens, res.RoutedTokens)
	for i, m := range res.Matches {
		sk := m.Skill
		prov := ""
		if sk.Scope != "" || sk.Source != "" {
			prov = fmt.Sprintf(" (%s/%s)", nonEmptyLabel(sk.Scope, "-"), nonEmptyLabel(sk.Source, "-"))
		}
		fmt.Fprintf(stdout, "%d. %-28s score=%.3f [lex=%.2f tri=%.2f exact=%.2f ctx=%.2f]%s %s\n",
			i+1, sk.Name, m.Score, m.Breakdown.BM25F, m.Breakdown.Trigram, m.Breakdown.Exact, m.Breakdown.RepoBoost, prov, sk.Description)
	}
	return 0
}

func nonEmptyLabel(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func runLoad(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("load", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	resource := fs.String("resource", "", "Relative Level-3 resource file")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "load requires a skill name or path")
		return 2
	}
	name := fs.Arg(0)

	r, _, err := loadRouter(roots, "", 0, true)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	sk, ok := r.Find(name)
	if !ok {
		fmt.Fprintf(stderr, "unknown skill: %s\n", name)
		return 1
	}
	if strings.TrimSpace(*resource) == "" {
		body, err := skill.LoadBody(sk)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "# %s\n\n%s\n", sk.Name, body)
		return 0
	}
	content, err := skill.LoadResource(sk, *resource)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprint(stdout, content)
	return 0
}

func runHook(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	harness := fs.String("harness", "", "Target harness (claude, codex, antigravity, cursor)")
	limit := fs.Int("limit", 3, "Max injected skills")
	minScore := fs.Float64("min-score", 0, "Override abstention score threshold")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	if *harness == "" {
		fmt.Fprintln(stderr, "hook requires --harness")
		return 2
	}
	r, _, err := loadRouter(roots, "", *minScore, true)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := hook.Run(ctx, hook.Harness(*harness), r, *limit, stdin, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func runMCP(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	minScore := fs.Float64("min-score", 0, "Override abstention score threshold")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	r, _, err := loadRouter(roots, "", *minScore, true)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	srv := &mcp.Server{Router: r, Version: Version}
	if err := srv.Serve(ctx, stdin, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func runEval(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	datasetPath := fs.String("dataset", "", "Evaluation dataset JSON file")
	ablation := fs.Bool("ablation", false, "Run all ablation strategies")
	outMD := fs.String("out-md", "", "Optional path to write Markdown report")
	outJSON := fs.String("out-json", "", "Optional path to write JSON report")
	minScore := fs.Float64("min-score", 0, "Override abstention score threshold")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	if *datasetPath == "" {
		fmt.Fprintln(stderr, "eval requires --dataset")
		return 2
	}
	ds, err := eval.LoadDataset(*datasetPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	resolved, err := resolveConfig(roots, "", *minScore)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var skills []skill.Skill
	if len(resolved.Roots) > 0 {
		skills, err = store.Discover(store.Options{RootSpecs: toRootSpecs(resolved), UseCache: false})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	cfg := index.DefaultConfig()
	if resolved.MinScore > 0 {
		cfg.MinScore = resolved.MinScore
	}
	modes := []index.Mode{index.ModeHybrid}
	if *ablation {
		modes = []index.Mode{index.ModeBM25Desc, index.ModeBM25F, index.ModeBM25FTrigram, index.ModeHybrid}
	}
	rep, err := eval.Run(ctx, skills, ds, cfg, modes, *ablation)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	md := eval.RenderMarkdown(rep)
	fmt.Fprint(stdout, md)
	if *outMD != "" {
		_ = os.MkdirAll(filepath.Dir(*outMD), 0o755)
		if err := os.WriteFile(*outMD, []byte(md), 0o644); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	if *outJSON != "" {
		_ = os.MkdirAll(filepath.Dir(*outJSON), 0o755)
		raw, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(*outJSON, append(raw, '\n'), 0o644); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	return 0
}

func runBench(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	iterations := fs.Int("iterations", 500, "Number of routing iterations")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	r, _, err := loadRouter(roots, "", 0, false)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	queries := []string{
		"fix failing typescript type check with prek",
		"create a git worktree for a feature branch",
		"inspect react component performance and accessibility",
		"compose adaptive layout for foldable tablet",
		"hello how are you today",
	}
	latencies := make([]int64, 0, *iterations)
	totalStart := time.Now()
	for i := 0; i < *iterations; i++ {
		q := queries[i%len(queries)]
		res, err := r.Route(ctx, router.Request{Query: q, Limit: 3})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		latencies = append(latencies, res.LatencyMicros)
	}
	totalElapsed := time.Since(totalStart)
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := latencies[(len(latencies)-1)*50/100]
	p95 := latencies[(len(latencies)-1)*95/100]
	p99 := latencies[(len(latencies)-1)*99/100]
	fmt.Fprintf(stdout, "Benchmarked %d iterations across %d skills in %s (p50=%d µs, p95=%d µs, p99=%d µs)\n",
		*iterations, len(r.Skills()), totalElapsed.Round(time.Millisecond), p50, p95, p99)
	return 0
}

func runInstallMetaSkill(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install-meta-skill", flag.ContinueOnError)
	fs.SetOutput(stderr)
	target := fs.String("target", "", "Target harness skills directory")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	if *target == "" {
		fmt.Fprintln(stderr, "install-meta-skill requires --target")
		return 2
	}
	dest, err := metaskill.Install(*target)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "Installed skillpick meta-skill at %s\n", dest)
	return 0
}

func runInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	includeStdFlag := fs.Bool("include-standard", false, "Also include standard .agents/skills and ~/.skillpick/skills roots")
	projectFlag := fs.Bool("project", false, "Write .skillpick.json in the current directory")
	force := fs.Bool("force", false, "Overwrite an existing config file")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}

	includeStdSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "include-standard" {
			includeStdSet = true
		}
	})
	includeStd := *includeStdFlag
	if !includeStdSet {
		includeStd = len(roots) == 0
	}

	cwd, err := os.Getwd()
	if err != nil && *projectFlag {
		fmt.Fprintln(stderr, err)
		return 1
	}

	targetPath := config.DefaultUserConfigPath("")
	if *projectFlag {
		targetPath = filepath.Join(cwd, config.ProjectConfigFilename)
	}
	if strings.TrimSpace(targetPath) == "" {
		fmt.Fprintln(stderr, "unable to determine config path")
		return 1
	}

	cfg := config.FileConfig{
		Roots:                roots,
		IncludeStandardRoots: &includeStd,
	}
	res, err := config.UpsertFile(targetPath, cfg, includeStdSet, cwd, "", 4, *force)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	switch {
	case res.Created:
		fmt.Fprintf(stdout, "Wrote skillpick config: %s\n", targetPath)
	case res.Changed:
		fmt.Fprintf(stdout, "Updated skillpick config: %s\n", targetPath)
	default:
		fmt.Fprintf(stdout, "Config already up to date: %s\n", targetPath)
	}
	for _, r := range res.AddedRoots {
		fmt.Fprintf(stdout, "Added root: %s\n", r)
	}
	for _, r := range res.SkippedExact {
		fmt.Fprintf(stdout, "Already configured: %s\n", r)
	}
	for _, ov := range res.SkippedSub {
		fmt.Fprintf(stdout, "Skipped %s: already covered by registered root %s\n", ov.Root, ov.Related)
	}
	for _, ov := range res.ParentNotes {
		fmt.Fprintf(stdout, "Note: %s also covers %s (%s keeps higher priority)\n", ov.Root, ov.Related, ov.Related)
	}
	fmt.Fprintln(stdout, "Next: run `skillpick doctor` to verify active roots.")
	return 0
}

func runSetup(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Optional skill root directories to embed in the snippet")
	harness := fs.String("harness", "", "Target harness (claude, codex, cursor, antigravity)")
	mode := fs.String("mode", "mcp", "Integration mode (mcp, hook)")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}

	h := strings.ToLower(strings.TrimSpace(*harness))
	switch hook.Harness(h) {
	case hook.HarnessClaude, hook.HarnessCodex, hook.HarnessCursor, hook.HarnessAntigravity:
	default:
		fmt.Fprintln(stderr, "setup requires --harness <claude|codex|cursor|antigravity>")
		return 2
	}

	m := strings.ToLower(strings.TrimSpace(*mode))
	if m != "mcp" && m != "hook" {
		fmt.Fprintln(stderr, "setup --mode must be mcp or hook")
		return 2
	}

	snippet, targetHint, err := renderSetupSnippet(h, m, roots)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	whatDoes := "checks every prompt in <1 ms and attaches matching skill hints automatically."
	if m == "mcp" {
		whatDoes = fmt.Sprintf("gives %s search_skills and load_skill tools to load matching skills on demand.", h)
	}

	fmt.Fprintf(stdout, "Paste this into %s, then restart %s.\n", targetHint, h)
	fmt.Fprintf(stdout, "What this does: %s\n", whatDoes)
	fmt.Fprintln(stdout, "Note: skillpick never edits your agent config files automatically.")
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, snippet)
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, "Add this to AGENTS.md / CLAUDE.md (use this OR `skillpick install-meta-skill --target <skills-dir>`, not both):")
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, renderAgentMDSnippet(m))
	return 0
}

func renderAgentMDSnippet(mode string) string {
	if mode == "hook" {
		return strings.TrimSpace(`## Skills (skillpick)
- When a [skillpick] prompt hint lists a relevant local skill, read its SKILL.md before acting.
- If the task pivots mid-turn to a domain not covered by loaded skills, run skillpick search "<task>" --cwd "<repo>" and read the matched SKILL.md.`)
	}
	return strings.TrimSpace(`## Skills (skillpick)
- When a task enters a domain or workflow not covered by loaded skills, call search_skills with the task and cwd.
- If a relevant skill matches, call load_skill before acting. If it abstains, continue normally without retrying.`)
}

func renderSetupSnippet(harnessName, mode string, roots []string) (string, string, error) {
	if mode == "mcp" {
		mcpArgs := []string{"mcp"}
		if len(roots) > 0 {
			mcpArgs = append(mcpArgs, "--roots", strings.Join(roots, ","))
		}
		if harnessName == string(hook.HarnessCodex) {
			rawArgs, _ := json.Marshal(mcpArgs)
			snippet := fmt.Sprintf("[mcp_servers.skillpick]\ncommand = \"skillpick\"\nargs = %s", string(rawArgs))
			return snippet, "~/.codex/config.toml", nil
		}
		payload := map[string]any{
			"mcpServers": map[string]any{
				"skillpick": map[string]any{
					"command": "skillpick",
					"args":    mcpArgs,
				},
			},
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return "", "", err
		}
		targetHint := "~/.claude.json (or project .mcp.json)"
		if harnessName == string(hook.HarnessCursor) {
			targetHint = "~/.cursor/mcp.json"
		} else if harnessName == string(hook.HarnessAntigravity) {
			targetHint = "your Antigravity MCP config JSON"
		}
		return string(raw), targetHint, nil
	}

	cmd := "skillpick hook --harness " + harnessName
	if len(roots) > 0 {
		cmd += " --roots " + strings.Join(roots, ",")
	}
	var payload any
	var targetHint string
	switch hook.Harness(harnessName) {
	case hook.HarnessClaude:
		targetHint = "~/.claude/settings.json"
		payload = map[string]any{
			"hooks": map[string]any{
				"UserPromptSubmit": []map[string]any{
					{"hooks": []map[string]any{{"type": "command", "command": cmd}}},
				},
			},
		}
	case hook.HarnessCodex:
		targetHint = "~/.codex/hooks.json"
		payload = map[string]any{
			"hooks": map[string]any{
				"UserPromptSubmit": []map[string]any{
					{"hooks": []map[string]any{{"type": "command", "command": cmd}}},
				},
			},
		}
	case hook.HarnessCursor:
		targetHint = "~/.cursor/hooks.json"
		payload = map[string]any{
			"version": 1,
			"hooks": map[string]any{
				"beforeSubmitPrompt": []map[string]any{
					{"command": cmd},
				},
			},
		}
	case hook.HarnessAntigravity:
		targetHint = "your Antigravity hooks JSON"
		payload = map[string]any{
			"PreInvocation": []map[string]any{
				{"command": cmd},
			},
		}
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", "", err
	}
	return string(raw), targetHint, nil
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return 2
	}
	resolved, err := resolveConfig(roots, "", 0)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	userStatus := "not set"
	if resolved.UserConfigFound {
		userStatus = "found"
	}
	projStatus := "not set"
	if resolved.ProjectConfigFound {
		projStatus = "found"
	}
	fmt.Fprintf(stdout, "User config: %s (%s)\n", resolved.UserConfigPath, userStatus)
	fmt.Fprintf(stdout, "Project config: %s (%s)\n", resolved.ProjectConfigPath, projStatus)

	var skills []skill.Skill
	var diag store.Diagnostics
	if len(resolved.Roots) == 0 {
		fmt.Fprintln(stdout, "Active roots (0): none — add skills to .agents/skills, pass --roots, or run `skillpick init`")
	} else {
		fmt.Fprintf(stdout, "Active roots (%d):\n", len(resolved.Roots))
		for _, r := range resolved.Roots {
			missingTag := ""
			if !r.Exists {
				missingTag = " [missing]"
			}
			fmt.Fprintf(stdout, "  - %s [%s, scope=%s]%s\n", r.Path, r.Source, nonEmptyLabel(r.Scope, "-"), missingTag)
		}
		skills, diag, err = store.DiscoverWithDiagnostics(store.Options{RootSpecs: toRootSpecs(resolved), UseCache: false})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}

	totalL1 := 0
	missingDesc := 0
	for _, sk := range skills {
		totalL1 += sk.Level1Tokens
		if strings.TrimSpace(sk.Description) == "" {
			missingDesc++
		}
	}
	fmt.Fprintf(stdout, "Discovered skills: %d (always-on baseline ~%d tokens; routed overhead ~%d tokens + top-K)\n",
		len(skills), totalL1, router.MetaSkillTokens)
	fmt.Fprintf(stdout, "Skills missing description: %d\n", missingDesc)
	fmt.Fprintf(stdout, "Shadowed skills: %d\n", len(diag.Shadowed))
	for _, sh := range diag.Shadowed {
		fmt.Fprintf(stdout, "  - %s: %s [%s] overridden by %s [%s]\n",
			sh.Name, sh.Path, nonEmptyLabel(sh.Scope, "-"), sh.WinnerPath, nonEmptyLabel(sh.WinnerScope, "-"))
	}
	fmt.Fprintf(stdout, "Skipped out-of-bounds symlinks: %d\n", len(diag.Skipped))
	for _, sk := range diag.Skipped {
		fmt.Fprintf(stdout, "  - %s -> %s (outside registered root %s)\n", sk.Path, sk.Target, sk.Root)
	}
	return 0
}
