# Retrieval & Benchmarks

## Hybrid Retrieval Pipeline

`skillpick` avoids heavy local ML runtimes while beating naive description-only matching through four general signals:

1. **Technical Identifier Tokenizer (`internal/index/tokenize.go`):**
   - Splits `snake_case`, `kebab-case`, `camelCase`, and `dot.notation` into component words while retaining original compounds.
   - Normalizes domain-standard abbreviations (`ts`, `js`, `a11y`, `k8s`, `e2e`, `wt`, `lint`, `perf`, `deps`, `auth`).
2. **Weighted Multi-Field BM25F (`internal/index/bm25.go`):**
   - `Name` (`3.5`), `Keywords` (`2.5`), `Description` (`2.2`), `Headings` (`1.3`), `Body` (`0.5`), with `k1 = 1.2`, `b = 0.75`.
   - **Body-only dampening:** Matches appearing *only* inside long `SKILL.md` prose (`metaHits == 0`) are dampened to `0.35x`, eliminating false alarms on long manuals.
   - Tracks high-IDF or compound exact identifier bonuses.
3. **Character 3-Gram TF-IDF Cosine (`internal/index/trigram.go`):**
   - Handles minor typos, inflections, and close compound variants.
4. **Lex-Gated Stack Context (`internal/context` + `internal/index/hybrid.go`):**
   - Inspects top-level manifests (`go.mod`, `Cargo.toml`, `package.json`, `build.gradle.kts`, `Dockerfile`, `*.tf`).
   - Context boost activates **only when** `lexScore >= 0.12` (or trigram threshold holds), preventing a Go or TypeScript repo from injecting irrelevant skills on greetings.
5. **Abstention Gate (`MinScore = 0.22` default):**
   - Abstains unless total score and minimum evidence thresholds hold.

Optional HTTP dense vector cosine (`OpenAIEmbedder` / `OllamaEmbedder`) with SHA-256 disk caching is implemented in `internal/index/vector.go` behind `ModeHybridVector`.

---

## Ablation Results

### 1. Reproducible 40-Skill Synthetic Suite (`evals/synthetic-dataset.json`, 60 cases)

| Strategy | Recall@1 | Recall@3 | Recall@5 | MRR | Abstain Acc | False Pos | Avg Tokens | Savings | p95 (µs) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `all_skills_baseline` | 0.0% | 0.0% | 100.0% | 0.025 | 0.0% | 100.0% | 1780 | 0.0% | 0 |
| `bm25_desc` | 55.6% | 57.8% | 57.8% | 0.567 | 100.0% | 0.0% | 120 | 93.3% | 200 |
| `bm25f` | 97.8% | 97.8% | 97.8% | 0.978 | 73.3% | 26.7% | 185 | 89.6% | 71 |
| `bm25f_trigram` | 97.8% | 97.8% | 97.8% | 0.978 | 86.7% | 13.3% | 181 | 89.8% | 1116 |
| **`hybrid`** | **97.8%** | **97.8%** | **97.8%** | **0.978** | **93.3%** | **6.7%** | **181** | **89.9%** | **782** |

Reproduce directly from a checkout:

```bash
skillpick eval --roots ./evals/synthetic-corpus --dataset ./evals/synthetic-dataset.json --ablation
```

### 2. Real-World 52-Skill Corpus (60 cases, anonymized summary)

| Strategy | Recall@1 | Recall@3 | Recall@5 | MRR | Abstain Acc | False Pos | Avg Tokens | Savings | p95 (µs) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `all_skills_baseline` | 0.0% | 0.0% | 100.0% | 0.019 | 0.0% | 100.0% | 8301 | 0.0% | 0 |
| `bm25_desc` | 46.7% | 53.3% | 53.3% | 0.500 | 100.0% | 0.0% | 227 | 97.3% | 156 |
| `bm25f` | 91.1% | 95.6% | 95.6% | 0.933 | 46.7% | 53.3% | 502 | 94.0% | 443 |
| `bm25f_trigram` | 91.1% | 95.6% | 95.6% | 0.933 | 60.0% | 40.0% | 489 | 94.1% | 2286 |
| **`hybrid`** | **91.1%** | **95.6%** | **95.6%** | **0.933** | **73.3%** | **26.7%** | **468** | **94.4%** | **1834** |

500-iteration microbenchmark across 52 real skills (`skillpick bench`): **`402 ms` total** (`p50 = 766 µs`, `p95 = 1,396 µs`).

---

## Writing Your Own Evaluation Dataset

Create a JSON file and run `skillpick eval --dataset my-eval.json --ablation` to test skill trigger precision before releasing skills to your team:

```json
{
  "name": "team-skills-eval",
  "cases": [
    {
      "id": "t01",
      "query": "add retry backoff for 429 API responses",
      "cwd_signals": ["typescript", "node"],
      "expected": ["api-rate-limit-retry"]
    },
    {
      "id": "n01",
      "query": "write a quick status update for Friday sync",
      "negative": true
    }
  ]
}
```
