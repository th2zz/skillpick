# CLI Reference

All `skillpick` subcommands accept flags **before, after, or mixed with** positional arguments. Use `--` to end flag parsing explicitly.

## Command Summary

| Command | Summary | Exit Codes |
| --- | --- | --- |
| `skillpick search <query>` | Rank local skills and print score breakdowns | `0` ok, `1` error, `2` usage |
| `skillpick load <name\|path>` | Print Level-2 `SKILL.md` body or Level-3 resource | `0` ok, `1` error/not found, `2` usage |
| `skillpick setup --harness <name>` | Print read-only harness config & `AGENTS.md` rule | `0` ok, `1` error, `2` usage |
| `skillpick init` | Idempotently create or merge roots config JSON | `0` ok, `1` error, `2` usage |
| `skillpick doctor` | Inspect configs, active roots, shadowed skills & skipped symlinks | `0` ok, `1` error, `2` usage |
| `skillpick mcp` | Run stdio JSON-RPC 2.0 MCP server | `0` EOF, `1` error, `2` usage |
| `skillpick hook --harness <name>` | Read prompt JSON on stdin, emit trailing-turn JSON | `0` ok, `1` error, `2` usage |
| `skillpick eval --dataset <file>` | Evaluate recall, MRR, abstention, tokens, and latency | `0` ok, `1` error, `2` usage |
| `skillpick bench` | Measure routing `p50`/`p95`/`p99` microseconds across N iterations | `0` ok, `1` error, `2` usage |
| `skillpick install-meta-skill` | Install compact ~90-token meta-skill `SKILL.md` | `0` ok, `1` error, `2` usage |
| `skillpick version` | Print `skillpick <version>` | `0` ok |

---

## Key Subcommands

### `skillpick search`

```bash
skillpick search "playwright e2e locators" --roots ~/vault --limit 3 --json
```

Flags:
- `--roots dir1,dir2` — Comma-separated roots (repeatable).
- `--cwd dir` — Repository directory for build-marker stack detection (defaults to current directory).
- `--limit int` — Maximum matches returned (default `3`).
- `--mode string` — Retrieval mode: `hybrid` (default), `bm25_desc`, `bm25f`, `bm25f_trigram`.
- `--min-score float` — Override abstention threshold (default `0.22`).
- `--json` — Emit machine-readable JSON (`Result`).

### `skillpick load`

```bash
skillpick load playwright-e2e
skillpick load playwright-e2e --resource references/locators.md
skillpick load /path/to/shadowed/deploy/SKILL.md
```

Resolves exact skill `name`, exact `SKILL.md` file path, or exact skill directory path (including shadowed copies inside registered roots).

### `skillpick init`

```bash
skillpick init --roots ~/my-skills,~/packs
skillpick init --project --roots ./team-skills --include-standard
skillpick init --force --roots ~/clean-reset
```

Flags:
- `--roots dir1,dir2` — Root directories to add in left-to-right priority order.
- `--include-standard` — Also include `.agents/skills` and `~/.skillpick/skills` alongside custom roots (defaults to `true` when `--roots` is empty, `false` when `--roots` is set).
- `--project` — Target `./.skillpick.json` instead of `~/.config/skillpick/config.json`.
- `--force` — Replace an existing config file instead of merging.

### `skillpick setup`

```bash
skillpick setup --harness <claude|codex|cursor|antigravity> [--mode mcp|hook] [--roots dir1,dir2]
```

Emits copy-paste JSON or TOML (`codex --mode mcp`) plus the matching mode-specific `AGENTS.md` snippet. Never modifies files on disk.

### `skillpick doctor`

```bash
skillpick doctor [--roots dir1,dir2]
```

Reports:
- User & project config discovery status
- Active roots with `[source]` (`flag`, `env`, `project-config`, `user-config`, `standard`) and `[scope]` (`project`, `user`, `custom`)
- Discovered skill count and always-on vs. routed token estimate
- `Shadowed skills` (overridden copies with paths and winner)
- `Skipped out-of-bounds symlinks` (exact link -> target paths rejected under confinement rules)

---

## Config JSON Schema (`.skillpick.json` / `~/.config/skillpick/config.json`)

```json
{
  "roots": [
    "~/my-skills",
    "~/skill-packs"
  ],
  "include_standard_roots": false,
  "min_score": 0.22
}
```
