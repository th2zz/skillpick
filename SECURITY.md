# Security Policy

## Local Execution & Path Confinement

- `skillpick load` and the MCP `load_skill` tool normalize relative paths, resolve symlinks with `filepath.EvalSymlinks`, and reject any path escaping the target skill directory (`ErrPathEscape`).
- `skillpick hook` handles malformed or oversized inputs defensively and emits valid harness no-op JSON rather than failing open with stack traces.
- Optional HTTP embedding adapters (`OpenAIEmbedder`, `OllamaEmbedder`) are opt-in and never transmit skill files unless explicitly configured.

## Reporting a Vulnerability

Please report security issues privately via GitHub Security Advisories or by contacting the maintainer before opening a public issue.
