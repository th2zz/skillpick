# Security Policy

## Privacy & Least-Privilege Discovery

- `skillpick` **never reads third-party coding-agent config files** (`~/.claude/settings.json`, `~/.codex/config.toml`, etc.) and **never transmits telemetry**.
- By default, discovery inspects only open/owned standard skill directories (`./.agents/skills`, `~/.agents/skills`, `~/.skillpick/skills`) unless explicitly overridden by `--roots`, `SKILLPICK_ROOTS`, `.skillpick.json`, or `~/.config/skillpick/config.json`.
- `skillpick setup` prints read-only integration snippets and never writes into harness config files.

## Local Execution & Path Confinement

- `skillpick` discovery (`internal/store`) resolves symlinked directories and `SKILL.md` targets with `filepath.EvalSymlinks` before reading and skips anything whose real path escapes every explicitly registered root. Symlinks to shared skills inside another registered root are allowed and deduplicated by canonical path.
- `skillpick load` and the MCP `load_skill` tool normalize relative paths, resolve symlinks with `filepath.EvalSymlinks`, and reject any path escaping the target skill directory (`ErrPathEscape`).
- `skillpick hook` handles malformed or oversized inputs defensively and emits valid harness no-op JSON rather than failing open with stack traces.
- Optional HTTP embedding adapters (`OpenAIEmbedder`, `OllamaEmbedder`) are opt-in and never transmit skill files unless explicitly configured.

## Reporting a Vulnerability

Please report security issues privately via GitHub Security Advisories or by contacting the maintainer before opening a public issue.
