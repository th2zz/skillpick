# Changelog

All notable changes to `skillpick` are documented in this file.

## [0.1.0] - 2026-12-07

### Added

- Zero-dependency Go `SKILL.md` parser with path-traversal-safe Level-3 resource loading (`internal/skill`).
- Multi-root skill discovery with mtime/size-fingerprinted disk cache (`internal/store`).
- Repository stack context detector (`internal/context`).
- Multi-field BM25F + char 3-gram + repo-context + optional HTTP vector retriever (`internal/index`).
- Stdio JSON-RPC 2.0 MCP server (`search_skills`, `load_skill`) and trailing-turn prompt hooks for Claude Code, Codex, Antigravity, and Cursor (`internal/mcp`, `internal/hook`).
- Controlled ablation evaluator (`all_skills_baseline`, `bm25_desc`, `bm25f`, `bm25f_trigram`, `hybrid`) and 40-skill synthetic benchmark (`internal/eval`, `evals/`).
