# skillpick

**`npx skills` installs Agent Skills. `skillpick` routes, loads, and tests them in under 1 ms—cutting always-on prompt bloat by up to 94%.**

[![CI](https://github.com/th2zz/skillpick/actions/workflows/ci.yml/badge.svg)](https://github.com/th2zz/skillpick/actions/workflows/ci.yml)
[![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go)](https://go.dev/)
[![Zero Dependencies](https://img.shields.io/badge/dependencies-zero-brightgreen)](#install)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

> **51 real skills benchmark:** `8,228` -> **`472` tokens/turn** (`94.3%` savings) · **`95.6%` Recall@3** · **`0.6 ms` p95** · **100% local, zero telemetry**

When you install 40–200 `SKILL.md` skills, coding agents inject every skill description into every turn. That burns **8,000–25,000 tokens per session** and causes overlapping skills to misfire.

`skillpick` fixes the runtime side in one static Go binary: it indexes local skill folders, ranks candidates with multi-field **BM25F + character 3-grams + repo stack signals**, abstains on ordinary chat, and delivers only the matching skills via **stdio MCP** or **trailing-turn prompt hooks** (keeping your system-prompt prefix cache intact).

---

## 30-Second Quick Start

Requires **Go 1.24+**. Zero external runtimes, Python venvs, or config files required when your skills live in `.agents/skills` or `~/.skillpick/skills`:

```bash
# 1. Install the static binary
go install github.com/th2zz/skillpick/cmd/skillpick@latest

# 2. Search your local skills (0.3 ms typical)
skillpick search "fix failing playwright e2e test"

# 3. Print a read-only integration snippet (nothing on disk is modified)
skillpick setup --harness claude --mode mcp
```

Using a custom skill vault (e.g. archived packs or a separate skill repo)? Initialize an explicit root config:

```bash
skillpick init --roots ~/my-skills,~/skill-packs
skillpick doctor
```

---

## How `skillpick` Complements `vercel-labs/skills`

`skillpick` does **not** replace `npx skills` ([vercel-labs/skills](https://github.com/vercel-labs/skills)). Each tool solves a different half of the Agent Skills lifecycle:

| Responsibility | `vercel-labs/skills` | `skillpick` |
| --- | --- | --- |
| **Role** | Package manager & installer | **Runtime router, loader & trigger-eval engine** |
| **Core jobs** | Install, lockfile, update, sync across agents | Sub-ms search, abstention, Level-2/3 progressive loading, ablation benchmarking |
| **Runtime cost** | Node.js CLI at install time | Single zero-dependency Go binary (<1 ms per prompt) |
| **Use together** | `npx skills add <repo>` into `.agents/skills` | `skillpick mcp` / `skillpick hook` / `skillpick eval` on `.agents/skills` |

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
| `bm25_desc` | 55.6% | 57.8% | 57.8% | 0.567 | 100.0% | 0.0% | 120 | 93.3% | 32 |
| `bm25f` | 97.8% | 97.8% | 97.8% | 0.978 | 73.3% | 26.7% | 185 | 89.6% | 69 |
| `bm25f_trigram` | 97.8% | 97.8% | 97.8% | 0.978 | 86.7% | 13.3% | 181 | 89.8% | 517 |
| **`hybrid`** | **97.8%** | **97.8%** | **97.8%** | **0.978** | **93.3%** | **6.7%** | **181** | **89.9%** | **547** |

Reproduce locally:

```bash
skillpick eval --roots ./evals/synthetic-corpus --dataset ./evals/synthetic-dataset.json --ablation
```

### 2. Real-World 51-Skill Production Corpus (60 cases, anonymized summary)

| Strategy | Recall@1 | Recall@3 | Recall@5 | MRR | Abstain Acc | False Pos | Avg Tokens | Savings | p95 (µs) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `all_skills_baseline` | 0.0% | 0.0% | 100.0% | 0.020 | 0.0% | 100.0% | 8228 | 0.0% | 0 |
| `bm25_desc` | 48.9% | 53.3% | 53.3% | 0.511 | 100.0% | 0.0% | 224 | 97.3% | 34 |
| `bm25f` | 93.3% | 95.6% | 95.6% | 0.944 | 46.7% | 53.3% | 511 | 93.8% | 118 |
| `bm25f_trigram` | 93.3% | 95.6% | 95.6% | 0.944 | 60.0% | 40.0% | 493 | 94.0% | 1306 |
| **`hybrid`** | **93.3%** | **95.6%** | **95.6%** | **0.944** | **73.3%** | **26.7%** | **472** | **94.3%** | **830** |

500-iteration microbenchmark across 51 real skills: **`p50 = 311 µs`**, **`p95 = 598 µs`**, **`p99 = 1,258 µs`**.

> **Honest limitation:** Pure lexical routing misses ~4–5% of zero-overlap paraphrases (for example, product names absent from `SKILL.md`) and can still trigger on coincidental words inside long manuals (`26.7%` false positives above). An optional 2nd-stage semantic reranker targets those borderline cases.

---

## CLI Reference

| Command | Purpose |
| --- | --- |
| `skillpick search <query>` | Rank local skills with score breakdown (`--roots`, `--cwd`, `--limit`, `--mode`, `--json`) |
| `skillpick load <name>` | Print Level-2 `SKILL.md` body or Level-3 `--resource <relpath>` |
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
- **`v0.2`:** Prebuilt releases (GoReleaser + Homebrew tap) and `skillpick lint` to flag overlapping skill descriptions, missing frontmatter, and dead triggers before release.
- **`v0.3`:** Optional borderline semantic reranker (`0.20–0.45` score band only) over HTTP/Ollama to close the remaining zero-overlap paraphrase and negative-abstention gap.

See [SPEC.md](SPEC.md) for package boundaries and scoring formulas, [CONTRIBUTING.md](CONTRIBUTING.md) for development checks, and [SECURITY.md](SECURITY.md) for confinement details.
