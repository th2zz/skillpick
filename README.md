# skillpick

**Fast local router and evaluator for Agent Skills (`SKILL.md`).** Keep 50–200 skills on disk and load only the 1–3 that match each prompt, in under 1 ms.

[![Docs](https://img.shields.io/badge/docs-th2zz.github.io%2Fskillpick-blue)](https://th2zz.github.io/skillpick/)
[![Release](https://img.shields.io/github/v/release/th2zz/skillpick)](https://github.com/th2zz/skillpick/releases/latest)
[![CI](https://github.com/th2zz/skillpick/actions/workflows/ci.yml/badge.svg)](https://github.com/th2zz/skillpick/actions/workflows/ci.yml)
[![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go)](https://go.dev/)
[![Zero Dependencies](https://img.shields.io/badge/dependencies-zero-brightgreen)](#1-install)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

> **52 real skills benchmark:** `8,301` -> **`468` tokens/turn** (`94.4%` savings) · **`95.6%` Recall@3** · **`0.8 ms` p50** · **100% local, zero telemetry**

When you install 40–200 `SKILL.md` skills, coding agents inject every skill description into every turn. That burns **8,000–25,000 tokens per session** and makes overlapping skills misfire.

`skillpick` fixes the runtime side in one static Go binary: it indexes your local `SKILL.md` folders, ranks candidates with multi-field **BM25F + character 3-grams + repo stack signals**, skips irrelevant chat cleanly, and tests whether your skills trigger accurately (`skillpick eval`). Works with any `SKILL.md` directory — git repos, local folders, or skills installed by any CLI into `.agents/skills`. Installers put skill files on disk; `skillpick` decides which ones to load per turn and tests whether they trigger accurately.

---

## Quick Start

### 1. Install

Download a prebuilt archive from [GitHub Releases](https://github.com/th2zz/skillpick/releases/latest), or build with Go 1.24+:

```bash
go install github.com/th2zz/skillpick/cmd/skillpick@latest
```

### 2. Try it on your local skills

By default, `skillpick` checks `./.agents/skills`, `~/.agents/skills`, and `~/.skillpick/skills` with zero config file required:

```bash
skillpick doctor
skillpick search "fix failing playwright e2e test"
```

Keep skills in custom folders (for example a shared vault or disabled packs)? Register paths in `PATH`-like left-to-right priority order (`init` is idempotent and merges safely; use `--force` to reset):

```bash
skillpick init --roots ~/my-skills,~/skill-packs
skillpick doctor
```

### 3. Connect to your coding agent (pick one mode)

`skillpick setup` prints the exact config block and target file for your harness without modifying any file on disk:

- **Automatic per-prompt hints (`--mode hook`) — zero agent effort:** Runs once per prompt in `<1 ms` and attaches the top 1–3 matching `SKILL.md` paths automatically (or nothing on general chat).
- **On-demand tools (`--mode mcp`) — works everywhere:** Gives your agent `search_skills` and `load_skill` tools so it searches and loads `SKILL.md` bodies or `references/` files only when needed.

Example for Claude Code:

```bash
# Print a hook snippet (automatic hints on every prompt)
skillpick setup --harness claude --mode hook

# Or print an MCP snippet (search_skills + load_skill tools)
skillpick setup --harness claude --mode mcp
```

Paste the printed JSON block into the path shown by `skillpick setup` (for example `~/.claude/settings.json` for hooks or `~/.claude.json` for MCP), then restart your coding agent. Supported harnesses: `claude`, `codex`, `cursor`, `antigravity`.

### 4. Tell your agent when to use `skillpick`

Choose **one** of these (do not add both):

- **Option A — Paste 2 lines into `AGENTS.md` / `CLAUDE.md`** (also printed by `skillpick setup` for your chosen mode):
  - **MCP mode:**
    ```markdown
    ## Skills (`skillpick`)
    - When a task enters a domain or workflow not covered by loaded skills, call `search_skills` with the task and `cwd`.
    - If a relevant skill matches, call `load_skill` before acting. If it abstains, continue normally without retrying.
    ```
  - **Hook mode:**
    ```markdown
    ## Skills (`skillpick`)
    - When a `[skillpick]` prompt hint lists a relevant local skill, read its `SKILL.md` before acting.
    - If the task pivots mid-turn to a domain not covered by loaded skills, run `skillpick search "<task>" --cwd "<repo>"` and read the matched `SKILL.md`.
    ```
- **Option B — Install the ~90-token `skillpick` meta-skill** instead of editing `AGENTS.md`:
  ```bash
  skillpick install-meta-skill --target ~/.agents/skills
  ```

---

## Privacy & Discovery Contract

`skillpick` respects strict local boundaries. **It never reads third-party harness configs** (such as `~/.claude/settings.json` or `~/.codex/config.toml`), **never scans vendor-private agent directories unless you explicitly add them**, and **never emits telemetry**.

Root directories resolve in 4 deterministic tiers (highest precedence wins):

| Priority | Source | Behavior |
| --- | --- | --- |
| **1** | `--roots dir1,dir2` | Explicit CLI flag; overrides all lower tiers. |
| **2** | `SKILLPICK_ROOTS` | Environment variable (`:` / `,` separated on Unix); overrides config files. |
| **3** | `.skillpick.json` & `~/.config/skillpick/config.json` | Optional JSON (`XDG_CONFIG_HOME` honored). Project config wins deduplication; standard roots included only if `"include_standard_roots": true`. |
| **4** | Standard open & owned defaults | `./.agents/skills`, `~/.agents/skills`, `~/.skillpick/skills` (existing directories only). |

Additional safety guarantees:
- **Path-confined Level-3 reads:** `load_skill` resolves symlinks with `filepath.EvalSymlinks` and rejects directory escapes (`ErrPathEscape`).
- **Manifest-only stack detection:** Repository context inspects only root/top-level build markers (`go.mod`, `Cargo.toml`, `package.json`, `build.gradle.kts`, `Dockerfile`, `*.tf`).
- **Opt-in network calls:** Optional dense embeddings (`OpenAI` / `Ollama`) run only when explicitly configured.

---

## Measured Benchmarks

### 1. Reproducible 40-Skill OSS Synthetic Suite ([`evals/synthetic-dataset.json`](evals/synthetic-dataset.json), 60 cases)

| Strategy | Recall@1 | Recall@3 | Recall@5 | MRR | Abstain Acc | False Pos | Avg Tokens | Savings | p95 (µs) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `all_skills_baseline` | 0.0% | 0.0% | 100.0% | 0.025 | 0.0% | 100.0% | 1780 | 0.0% | 0 |
| `bm25_desc` | 55.6% | 57.8% | 57.8% | 0.567 | 100.0% | 0.0% | 120 | 93.3% | 272 |
| `bm25f` | 97.8% | 97.8% | 97.8% | 0.978 | 73.3% | 26.7% | 185 | 89.6% | 94 |
| `bm25f_trigram` | 97.8% | 97.8% | 97.8% | 0.978 | 86.7% | 13.3% | 181 | 89.8% | 1633 |
| **`hybrid`** | **97.8%** | **97.8%** | **97.8%** | **0.978** | **93.3%** | **6.7%** | **181** | **89.9%** | **1025** |

Reproduce locally:

```bash
skillpick eval --roots ./evals/synthetic-corpus --dataset ./evals/synthetic-dataset.json --ablation
```

### 2. Real-World 52-Skill Production Corpus (60 cases, anonymized summary)

| Strategy | Recall@1 | Recall@3 | Recall@5 | MRR | Abstain Acc | False Pos | Avg Tokens | Savings | p95 (µs) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `all_skills_baseline` | 0.0% | 0.0% | 100.0% | 0.019 | 0.0% | 100.0% | 8301 | 0.0% | 0 |
| `bm25_desc` | 46.7% | 53.3% | 53.3% | 0.500 | 100.0% | 0.0% | 227 | 97.3% | 140 |
| `bm25f` | 91.1% | 95.6% | 95.6% | 0.933 | 46.7% | 53.3% | 502 | 94.0% | 437 |
| `bm25f_trigram` | 91.1% | 95.6% | 95.6% | 0.933 | 60.0% | 40.0% | 489 | 94.1% | 2410 |
| **`hybrid`** | **91.1%** | **95.6%** | **95.6%** | **0.933** | **73.3%** | **26.7%** | **468** | **94.4%** | **1922** |

500-iteration microbenchmark across 52 real skills: **`p50 = 809 µs`**, **`p95 = 1,564 µs`**, **`p99 = 2,665 µs`**.

> **Honest limitation:** Pure lexical routing misses ~4–5% of zero-overlap paraphrases (for example, product names absent from `SKILL.md`) and can still trigger on coincidental words inside long manuals (`26.7%` false positives above). An optional 2nd-stage semantic reranker targets those borderline cases.

---

## CLI Reference

| Command | Purpose |
| --- | --- |
| `skillpick search <query>` | Rank local skills with score breakdown (`--roots`, `--cwd`, `--limit`, `--mode`, `--json`) |
| `skillpick load <name\|path>` | Print Level-2 `SKILL.md` body or Level-3 `--resource <relpath>` |
| `skillpick setup --harness <name>` | Print copy-paste read-only config (`--mode mcp\|hook`) for `claude`, `codex`, `cursor`, `antigravity` |
| `skillpick init` | Write `~/.config/skillpick/config.json` (or `--project` `.skillpick.json`) with custom `--roots` |
| `skillpick doctor` | Inspect resolved config files, active roots with source provenance, and token counts |
| `skillpick mcp` | Serve `search_skills` and `load_skill` over stdio JSON-RPC 2.0 |
| `skillpick hook --harness <name>` | Read prompt JSON from stdin and emit trailing-turn context or no-op JSON |
| `skillpick eval --dataset <file>` | Run precision/recall/abstention/token-savings ablations on your own skill corpus |
| `skillpick bench` | Measure routing p50/p95/p99 latency on your skill library |
| `skillpick install-meta-skill` | Install the ~90-token `skillpick` meta-skill into a target directory |

---

## Roadmap

- **`v0.1` (Current):** Zero-dependency Go binary, privacy-first discovery contract, BM25F + trigram + stack context router, stdio MCP + 4-harness hooks, `setup`/`init`/`doctor` onboarding, and controlled `eval` harness.
- **`v0.2`:** Homebrew tap and `skillpick lint` to flag overlapping skill descriptions, missing frontmatter, and dead triggers before release.
- **`v0.3`:** Optional borderline semantic reranker (`0.20–0.45` score band only) over HTTP/Ollama to close the remaining zero-overlap paraphrase and negative-abstention gap.

See the full [documentation site](https://th2zz.github.io/skillpick/) (agent index: [`llms.txt`](https://th2zz.github.io/skillpick/v0/llms.txt)), [SPEC.md](SPEC.md) for architecture details, [CONTRIBUTING.md](CONTRIBUTING.md) for development checks, and [SECURITY.md](SECURITY.md) for confinement rules.
