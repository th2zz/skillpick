# Changelog

All notable changes to `skillpick` are documented in this file.

## [Unreleased]

### Fixed

- Confined skill discovery (`internal/store`) to explicitly registered roots by resolving symlinked directories and `SKILL.md` targets before reading, while allowing shared symlinks targeting another registered root.
- Preserved distinct skills sharing a `name` with deterministic unique IDs, `scope`/`source`/`path` provenance across CLI/MCP/hooks, and explicit disambiguation on `load_skill` / `skillpick load`.
- Supported interspersed CLI flags before, after, or mixed with positional query/name arguments across all subcommands.

## [0.1.0] - 2026-12-07

### Added

- Zero-dependency Go `SKILL.md` parser with path-traversal-safe Level-3 resource loading (`internal/skill`).
- Privacy-first 4-tier root discovery contract (`internal/config`, `internal/store`) scanning only explicit roots or open `.agents/skills` / `~/.skillpick/skills` defaults without reading vendor configs.
- Zero-touch `skillpick setup` (read-only harness snippets) and `skillpick init` / `skillpick doctor` onboarding (`internal/cli`).
- Repository stack context detector (`internal/context`).
- Multi-field BM25F + char 3-gram + repo-context + optional HTTP vector retriever (`internal/index`).
- Stdio JSON-RPC 2.0 MCP server (`search_skills`, `load_skill`) and trailing-turn prompt hooks for Claude Code, Codex, Antigravity, and Cursor (`internal/mcp`, `internal/hook`).
- Controlled ablation evaluator (`all_skills_baseline`, `bm25_desc`, `bm25f`, `bm25f_trigram`, `hybrid`) and 40-skill synthetic benchmark (`internal/eval`, `evals/`).
