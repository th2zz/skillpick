# Architecture & Versioning

## Orthogonal Package Design

| Package | Responsibility |
| --- | --- |
| `internal/config` | 4-tier privacy-first root discovery (`flag` > `env` > `.skillpick.json` / `~/.config/skillpick/config.json` > standard open/owned defaults) and idempotent `UpsertFile`. |
| `internal/skill` | Parse `SKILL.md` frontmatter, headings, body, Level-3 resources; enforce `EvalSymlinks` `ErrPathEscape` containment on reads. |
| `internal/store` | Multi-root discovery, trust-scoped symlink confinement, first-root-wins precedence, shadowed/skipped diagnostics, mtime/size-fingerprinted v3 disk cache. |
| `internal/context` | Bounded root + 1-level repository stack detection (`go.mod`, `Cargo.toml`, `package.json`, `prek.toml`, etc.) and synthetic eval signals. |
| `internal/index` | Technical tokenizer, 5-field BM25F, character 3-grams, optional HTTP `VectorEmbedder`, selectable ablation modes. |
| `internal/router` | Coordinates retrieval + context signals, exact-path shadowed fallback, abstention, and token-savings telemetry. |
| `internal/mcp` | Pure-Go stdio JSON-RPC 2.0 MCP server (`search_skills`, `load_skill`). |
| `internal/hook` | Harness adapters (`claude`, `codex`, `antigravity`, `cursor`) emitting trailing-turn context JSON or clean no-ops. |
| `internal/metaskill` | Renders and installs the compact `skillpick` `SKILL.md` meta-skill. |
| `internal/eval` | Controlled ablation runner reporting Recall@K, MRR, Precision@3, AbstentionAccuracy, TokenSavingsPct, and latency percentiles. |
| `internal/cli` | Flag parsing (supporting interspersed flags), command dispatch, and compiled-binary E2E onboarding test suite. |

## Documentation Versioning Policy

Source documentation lives inside the main `th2zz/skillpick` repository under `docs/` and is reviewed alongside code changes via pull requests.

When a release tag (`vMAJOR.MINOR.PATCH`) is published, [`scripts/publish-docs.py`](https://github.com/th2zz/skillpick/blob/main/scripts/publish-docs.py) builds and updates **one entry per major version** on the documentation site:

- `v0.1.3` -> updates `/skillpick/v0/` and `versions.json` (`"title": "v0 (v0.1.3)"`)
- Later `v0.2.0` -> replaces `/skillpick/v0/` in place (`"title": "v0 (v0.2.0)"`)
- Future `v1.0.0` -> creates `/skillpick/v1/` as `latest` while keeping `/skillpick/v0/` selectable from the version dropdown.

## Roadmap

- **`v0.1` (Current):** Zero-dependency Go binary, privacy-first discovery & trust-scoped symlinks, idempotent `init`, `setup`, `doctor`, BM25F + trigram hybrid router, stdio MCP + 4-harness hooks, `eval` suite, and compiled-binary E2E onboarding tests.
- **`v0.2`:** `skillpick lint` to detect overlapping skill descriptions, missing frontmatter, and dead triggers before publishing skills, plus Homebrew tap distribution.
- **`v0.3`:** Optional borderline semantic reranker (`0.20–0.45` score band only) over HTTP/Ollama to resolve zero-overlap paraphrases and hard negative prompts.
