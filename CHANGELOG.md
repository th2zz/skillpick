# Changelog

All notable changes to `skillpick` are documented in this file.

## [0.1.3] - 2026-12-07

### Added

- Versioned MkDocs Material documentation site under `docs/` (`Getting Started`, `Discovery & Privacy`, `CLI Reference`, `Integrations`, `Retrieval & Benchmarks`, `Architecture & Versioning`, and `llms.txt`), published at `https://th2zz.github.io/skillpick/` with one latest minor/patch build per major version via `scripts/publish-docs.py` and `.github/workflows/docs.yml`.
- Idempotent, overlap-aware `skillpick init --roots` (`internal/config.UpsertFile`) following left-to-right `PATH`-like root precedence: skips exact duplicates, skips covered subfolders within `maxDepth=4`, preserves priority if a parent is added after a subfolder, and keeps `--force` as an explicit reset.
- Mode-specific `AGENTS.md` / `CLAUDE.md` onboarding snippets printed by `skillpick setup` and documented in `README.md` (distinct rules for `--mode mcp` vs `--mode hook`, paired with `install-meta-skill` as an alternative).
- Compiled-binary end-to-end onboarding test suite (`internal/cli/e2e_test.go`) exercising `init` -> `doctor` -> `setup` -> live `mcp` and `hook` subprocess execution across all four supported harnesses.

## [0.1.2] - 2026-12-07

### Fixed

- Enabled exact-path loading (`skillpick load <path>` and MCP `load_skill(path=...)`) for shadowed same-name skills within registered roots without narrowing `--roots` and without adding shadowed copies to search results, hooks, or name lookups.

## [0.1.1] - 2026-12-07

### Fixed

- Added trust-scoped symlink confinement (`internal/store`): project roots, custom configs, and `--roots`/`SKILLPICK_ROOTS` strictly confine symlinks to registered roots, while user-home standard defaults (`~/.agents/skills`, `~/.skillpick/skills`) allow 1st-level user-placed skill directory symlinks while still confining their inner files.
- Restored first-root-wins precedence (`project` overrides `user`) for duplicate skill names so routing stays clean without wasted top-K slots or agent retries, while reporting shadowed copies and skipped out-of-bounds symlinks transparently in `skillpick doctor` and attaching `scope`/`source`/`path` provenance across CLI, MCP, and hooks.
- Supported interspersed CLI flags before, after, or mixed with positional query/name arguments across all subcommands (`skillpick load <name|path>` supported).

## [0.1.0] - 2026-12-07

### Added

- Zero-dependency Go `SKILL.md` parser with path-traversal-safe Level-3 resource loading (`internal/skill`).
- Privacy-first 4-tier root discovery contract (`internal/config`, `internal/store`) scanning only explicit roots or open `.agents/skills` / `~/.skillpick/skills` defaults without reading vendor configs.
- Zero-touch `skillpick setup` (read-only harness snippets) and `skillpick init` / `skillpick doctor` onboarding (`internal/cli`).
- Repository stack context detector (`internal/context`).
- Multi-field BM25F + char 3-gram + repo-context + optional HTTP vector retriever (`internal/index`).
- Stdio JSON-RPC 2.0 MCP server (`search_skills`, `load_skill`) and trailing-turn prompt hooks for Claude Code, Codex, Antigravity, and Cursor (`internal/mcp`, `internal/hook`).
- Controlled ablation evaluator (`all_skills_baseline`, `bm25_desc`, `bm25f`, `bm25f_trigram`, `hybrid`) and 40-skill synthetic benchmark (`internal/eval`, `evals/`).
