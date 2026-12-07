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
var Version = "0.1.0"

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
  skillpick load <name> [--resource relpath] [--roots dir1,dir2]
  skillpick hook --harness <claude|codex|antigravity|cursor> [--roots dir1,dir2] [--limit 3]
  skillpick mcp [--roots dir1,dir2]
  skillpick eval --dataset <file.json> [--roots dir1,dir2] [--ablation] [--out-md file] [--out-json file]
  skillpick bench [--roots dir1,dir2] [--iterations 500]
  skillpick install-meta-skill --target <skills-dir>
  skillpick doctor [--roots dir1,dir2]
  skillpick version`)
}

func loadRouter(roots []string, minScore float64, useCache bool) (*router.Router, error) {
	skills, err := store.Discover(store.Options{Roots: roots, UseCache: useCache})
	if err != nil {
		return nil, err
	}
	cfg := index.DefaultConfig()
	if minScore > 0 {
		cfg.MinScore = minScore
	}
	return router.New(skills, cfg), nil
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
	if err := fs.Parse(args); err != nil {
		return 2
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		fmt.Fprintln(stderr, "search requires a query")
		return 2
	}

	r, err := loadRouter(roots, *minScore, true)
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
		fmt.Fprintf(stdout, "%d. %-28s score=%.3f [lex=%.2f tri=%.2f exact=%.2f ctx=%.2f] %s\n",
			i+1, m.Skill.Name, m.Score, m.Breakdown.BM25F, m.Breakdown.Trigram, m.Breakdown.Exact, m.Breakdown.RepoBoost, m.Skill.Description)
	}
	return 0
}

func runLoad(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("load", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	resource := fs.String("resource", "", "Relative Level-3 resource file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "load requires a skill name")
		return 2
	}
	name := fs.Arg(0)

	r, err := loadRouter(roots, 0, true)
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
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *harness == "" {
		fmt.Fprintln(stderr, "hook requires --harness")
		return 2
	}
	r, err := loadRouter(roots, *minScore, true)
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
	if err := fs.Parse(args); err != nil {
		return 2
	}
	r, err := loadRouter(roots, *minScore, true)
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
	if err := fs.Parse(args); err != nil {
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
	skills, err := store.Discover(store.Options{Roots: roots, UseCache: false})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	cfg := index.DefaultConfig()
	if *minScore > 0 {
		cfg.MinScore = *minScore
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
	if err := fs.Parse(args); err != nil {
		return 2
	}
	r, err := loadRouter(roots, 0, false)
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
	if err := fs.Parse(args); err != nil {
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

func runDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var roots stringList
	fs.Var(&roots, "roots", "Skill root directories")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	effectiveRoots := []string(roots)
	if len(effectiveRoots) == 0 {
		effectiveRoots = store.DefaultRoots()
	}
	skills, err := store.Discover(store.Options{Roots: effectiveRoots, UseCache: false})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	totalL1 := 0
	missingDesc := 0
	for _, sk := range skills {
		totalL1 += sk.Level1Tokens
		if strings.TrimSpace(sk.Description) == "" {
			missingDesc++
		}
	}
	fmt.Fprintf(stdout, "Roots (%d): %s\n", len(effectiveRoots), strings.Join(effectiveRoots, ", "))
	fmt.Fprintf(stdout, "Discovered skills: %d (always-on baseline ~%d tokens; routed overhead ~%d tokens + top-K)\n",
		len(skills), totalL1, router.MetaSkillTokens)
	fmt.Fprintf(stdout, "Skills missing description: %d\n", missingDesc)
	return 0
}
