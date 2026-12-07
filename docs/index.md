# skillpick

**Fast local router, progressive loader, and trigger evaluator for Agent Skills (`SKILL.md`).**

When you keep 40–200 `SKILL.md` skills on disk, coding agents normally inject every skill description into every turn. That wastes **8,000–25,000 tokens per session** and causes unrelated skills to trigger on general chat.

`skillpick` indexes your local `SKILL.md` directories in a single zero-dependency Go binary, ranks candidates in **under 1 ms**, abstains cleanly on non-skill prompts, and loads only the matching skills via **prompt hooks**, **stdio MCP tools**, or **CLI**.

> **Measured impact on 52 real skills:** `8,301` -> **`468` tokens/turn** (**`94.4%` token savings**) · **`95.6%` Recall@3** · **`<1 ms` median routing** · **100% local, zero telemetry**

## What `skillpick` Does (and Does Not Do)

- **Installers** put `SKILL.md` files on disk.
- **`skillpick`** decides which installed skills belong on each prompt, loads their Level-2 `SKILL.md` bodies and Level-3 `references/` files safely, and measures trigger quality (`skillpick eval`).
- **No heavy runtime:** Ships as a static binary with zero third-party dependencies, zero background daemons, and zero external network calls by default.

## Quick Links

- **New to `skillpick`?** Start with [Getting Started](getting-started.md).
- **Configuring folders & symlinks?** Read [Discovery & Privacy](discovery-and-privacy.md).
- **Wiring Claude Code, Codex, Cursor, or Antigravity?** See [Integrations (MCP & Hooks)](integrations.md).
- **Looking up exact commands & flags?** Check [CLI Reference](cli-reference.md).
- **Evaluating trigger quality?** Read [Retrieval & Benchmarks](retrieval-and-benchmarks.md).
- **Agent reader?** Fetch the compact plain-text index at [`llms.txt`](llms.txt).
