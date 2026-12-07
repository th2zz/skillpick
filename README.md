# skillpick

**Progressive Agent Skill router, MCP server, and prompt-hook engine in a single zero-dependency Go binary.**

Stop paying 8,000–25,000 always-on Level-1 tokens on every turn when you have 40–200 installed `SKILL.md` skills.

`skillpick` indexes your skill library across local directories (and disabled packs), ranks candidates in **under 1 ms** using multi-field **BM25F + character 3-grams + repository stack context**, and delivers only the relevant skills via **trailing-turn prompt hooks** (preserving system-prompt prefix caching) or **stdio MCP tools** (`search_skills`, `load_skill`).

---

## Measured Benchmarks

### 1. Reproducible 40-Skill OSS Synthetic Suite (`evals/synthetic-dataset.json`, 60 cases)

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

### Key Findings & Honest Constraints

1. **Multi-field `BM25F` beats description-only search massively** (`48.9%` -> `93.3%` Recall@1 on 51 real skills) because real `SKILL.md` files place concrete commands, file extensions, and examples in headings and body text.
2. **Body-only dampening cuts false triggers on long manuals:** Dampening hits that never match `name`, `keywords`, `description`, or `headings` lifted real-corpus abstention accuracy from `46.7%` (`bm25f`) to `73.3%` (`hybrid`).
3. **Lexical retrieval still hits a semantic ceiling (~4–5% of queries):** Pure paraphrases that use concrete product names instead of abstract skill terms (or conversational false positives with coincidental words like `balance` or `status`) benefit from an optional 2nd-stage semantic vector/reranker pass.
4. **Prompt-cache safety:** Hooks inject matched skill stubs into trailing per-turn context (`additionalContext` / `injectSteps`) rather than rewriting the static system prompt.

---

## Install

Requires Go 1.24+ (zero third-party dependencies):

```bash
git clone https://github.com/th2zz/skillpick.git
cd skillpick
go install ./cmd/skillpick
```

## Quickstart

### Inspect & search local skills

```bash
skillpick doctor --roots ~/my-skills,~/skill-packs
skillpick search --roots ~/my-skills "fix failing playwright e2e test"
skillpick load --roots ~/my-skills playwright-e2e
```

### Wire as a stdio MCP server (`search_skills`, `load_skill`)

```json
{
  "mcpServers": {
    "skillpick": {
      "command": "skillpick",
      "args": ["mcp", "--roots", "/path/to/skill-vault"]
    }
  }
}
```

Optionally install the ~90-token `skillpick` meta-skill into your harness skills folder:

```bash
skillpick install-meta-skill --target ~/.claude/skills
```

### Wire as a trailing-turn prompt hook

Supported harnesses: `claude`, `codex`, `antigravity`, `cursor`:

```bash
# Claude Code / Codex UserPromptSubmit hook
skillpick hook --harness claude --roots /path/to/skill-vault

# Antigravity PreInvocation hook
skillpick hook --harness antigravity --roots /path/to/skill-vault

# Cursor beforeSubmitPrompt hook
skillpick hook --harness cursor --roots /path/to/skill-vault
```

## Architecture

See [SPEC.md](SPEC.md) for package boundaries, scoring formulas, MCP/hook contracts, and evaluation metrics.
