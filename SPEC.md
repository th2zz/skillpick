# `skillpick` Specification

## 1. Problem & Non-Goals

Coding agents implementing the Agent Skills (`SKILL.md`) format inject Level-1 metadata (skill `name` + `description`) for every installed skill into every session turn. At 50–200 installed skills, this causes two failures:

1. **Context tax:** 8,000–25,000 always-on tokens are spent per session before user work starts.
2. **Routing degradation:** Overlapping skill descriptions increase false triggers and missed recalls.

### Non-Goals

- `skillpick` is a **runtime retrieval, progressive-delivery, and trigger-eval engine**, not a static dotfile/symlink manager and not a skill package installer. Installers put `SKILL.md` files on disk; `skillpick` decides which ones to load per turn and tests whether they trigger accurately.
- `skillpick` ships with **zero external runtime dependencies** (no Python venv, no PyTorch, no local ONNX runtime). Optional semantic embeddings use standard HTTP endpoints when configured.

## 2. Concrete Architectural Constraints

1. **Native Harness Level-1 Disclosure:** Current harnesses automatically load all `SKILL.md` directories in their scanned folders. Therefore, `skillpick` must support scanning **external/unmounted skill libraries** (such as a skill vault or disabled pack folders) while exposing only a ~90-token `skillpick` meta-skill + MCP/hook delivery in the harness folder.
2. **Prompt-Cache Preservation:** Mutating the system prompt per turn invalidates prefix caches and increases cost. Hook adapters inject routed candidates into **trailing per-turn context** (`additionalContext` / `injectSteps`) rather than rewriting the static system prompt.
3. **Lexical vs. Semantic Ceiling:** Technical skill routing relies heavily on exact identifiers (`tsrs`, `prek`, `Compose`, `Playwright`, `worktree`), where BM25F excels in <5 ms. Pure paraphrases with zero shared tokens between prompt and `SKILL.md` require either richer skill trigger phrases, char n-grams, or an optional semantic embedder/reranker.
4. **Abstention Discipline:** Generic prompts ("hello", "fix typo in README") must not force irrelevant skills into context. Retrieval must enforce a calibrated minimum score and minimum lexical/trigram evidence before injecting skills.

## 3. Orthogonal Package Boundaries

| Package | Responsibility |
| --- | --- |
| `internal/config` | Resolve 4-tier privacy-first roots (`--roots` > `SKILLPICK_ROOTS` > `.skillpick.json` / `~/.config/skillpick/config.json` > standard `.agents/skills` & `~/.skillpick/skills`) without reading vendor configs. |
| `internal/skill` | Parse `SKILL.md` frontmatter, headings, body, Level-3 resource tree; enforce path-traversal confinement on resource reads. |
| `internal/store` | Multi-root skill discovery (flat + nested pack roots), trust-scoped symlink confinement, first-root-wins deduplication with shadowed/skipped diagnostics, mtime/size-fingerprinted v3 disk cache. |
| `internal/context` | Bounded `cwd` inspection (root + 1 level) for stack markers (`Cargo.toml`, `go.mod`, `package.json`, `build.gradle.kts`, `prek.toml`, etc.) and injectable eval signals. |
| `internal/index` | Technical tokenizer, multi-field BM25F, character 3-gram TF-IDF cosine, optional HTTP `VectorEmbedder` (`OpenAI` / `Ollama`), and selectable retrieval modes for ablations. |
| `internal/router` | Combines index + context signals into ranked matches, score breakdowns, abstention decisions, and token-savings telemetry. |
| `internal/mcp` | Pure-Go JSON-RPC 2.0 stdio MCP server exposing `search_skills` and `load_skill`. |
| `internal/hook` | Harness adapters (`claude`, `codex`, `antigravity`, `cursor`) emitting trailing-turn context JSON or clean no-ops on abstention. |
| `internal/metaskill` | Generates and installs the compact `skillpick` `SKILL.md` meta-skill. |
| `internal/eval` | Controlled ablation runner (`all_skills_baseline`, `bm25_desc`, `bm25f`, `bm25f_trigram`, `hybrid`, `hybrid_vector`) computing Recall@K, MRR, Precision@3, AbstentionAccuracy, TokenSavingsPct, and p50/p95/p99 latency. |
| `internal/cli` | Flag parsing and command dispatch (`search`, `load`, `setup`, `init`, `doctor`, `mcp`, `hook`, `eval`, `bench`, `install-meta-skill`, `version`). |

## 4. Privacy-First Discovery Contract

- **No third-party config scraping:** `skillpick` never parses external agent config files (`~/.claude/settings.json`, `~/.codex/config.toml`, etc.) and never scans vendor-private skill directories (`.claude`, `.codex`, `.gemini`, `.cursor`) unless the user explicitly configures them.
- **4-tier precedence:** `--roots` flag > `SKILLPICK_ROOTS` env > optional `.skillpick.json` + `~/.config/skillpick/config.json` > standard existing open/owned defaults (`./.agents/skills`, `~/.agents/skills`, `~/.skillpick/skills`).
- **Explicit override semantics:** Passing `--roots`, setting `SKILLPICK_ROOTS`, or listing custom `"roots"` in config disables standard defaults unless `"include_standard_roots": true` is also set.
- **Trust-scoped symlink confinement & precedence diagnostics:** Project and explicit roots confine symlinks strictly to registered roots; user-home standard roots (`~/.agents/skills`, `~/.skillpick/skills`) allow 1st-level user-placed skill symlinks while confining inner files. Duplicate skill names use first-registered-root precedence (`project` overrides `user`) so agents never hit ambiguity loops, and `skillpick doctor` surfaces shadowed copies and skipped out-of-bounds symlinks transparently.
- **Read-only onboarding (`setup`):** `skillpick setup` prints harness snippets without modifying user harness files on disk.

## 5. Retrieval & Scoring Contract

- **Tokenization:** Split `snake_case`, `kebab-case`, `camelCase`, and `dot.notation`; retain original compound tokens; apply conservative English suffix normalization and domain-general abbreviations (`ts`, `js`, `a11y`, `k8s`, `e2e`, `wt`, `lint`, `perf`, `deps`, `auth`).
- **BM25F Fields & Weights:** `Name` (`3.5`), `Keywords` (`2.5`), `Description` (`2.2`), `Headings` (`1.3`), `Body` (`0.5`), with `k1 = 1.2`, `b = 0.75`.
- **Hybrid Formula:**
  - Normalized lexical score `S_lex` (from BM25F + exact name/token match bonus)
  - Char 3-gram cosine `S_tri`
  - Repo-context boost `S_ctx` applied **only when** `S_lex + S_tri > 0` (breaks ties in favor of active repo stack without triggering irrelevant skills on generic chat)
  - Optional normalized vector cosine `S_vec` when an `Embedder` is configured
- **Abstention Gate:** Abstain (`Abstained = true`, empty `Matches`) when top score `< MinScore` OR lexical/trigram overlap fails minimum evidence (`MaxMatchedTerms < 1` and `S_tri < MinTrigramOnly` and `S_vec < MinVectorOnly`).

## 6. Progressive Delivery Contracts

- **MCP (`skillpick mcp`):**
  - `search_skills(query, cwd?, limit?)` -> ranked candidate summaries (Level 1 + match reason + Level-3 file list) or explicit abstention notice.
  - `load_skill(name, resource?)` -> Level-2 `SKILL.md` body, or Level-3 file inside `references/`, `scripts/`, `assets/` after symlink-resolved containment verification.
- **Hooks (`skillpick hook --harness <name>`):**
  - `claude` / `codex`: `UserPromptSubmit` -> `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"..."}}` or `{}`
  - `antigravity`: `PreInvocation` -> `{"injectSteps":[{"systemMessage":{"systemMessage":"..."}}],"terminationBehavior":""}` or `{}`
  - `cursor`: `beforeSubmitPrompt` -> `{"continue":true,"additionalContext":"..."}` or `{"continue":true}`

## 7. Roadmap

1. **`v0.1`:** Offline hybrid BM25F + trigram router, MCP + prompt hooks, 4-tier privacy contract, `setup`/`init` onboarding, and controlled `eval`.
2. **`v0.2`:** Release binaries (GoReleaser + Homebrew) and `skillpick lint` for skill trigger overlap and frontmatter diagnostics.
3. **`v0.3`:** Optional borderline semantic reranker (`0.20–0.45` score band) to handle zero-overlap paraphrases and hard negative queries.
