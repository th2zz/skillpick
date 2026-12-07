# Discovery & Privacy Contract

`skillpick` enforces strict local least-privilege rules so cloned repositories cannot read outside files and personal harness configs stay private.

## 1. Zero Third-Party Scraping & Zero Telemetry

- `skillpick` **never reads third-party agent config files** (`~/.claude/settings.json`, `~/.codex/config.toml`, Cursor settings, etc.).
- `skillpick` **never scans vendor-private skill directories** (`.claude/skills`, `.codex/skills`, `.cursor/skills`, `.gemini/config/skills`) unless you explicitly add them via `--roots`, `SKILLPICK_ROOTS`, `.skillpick.json`, or `~/.config/skillpick/config.json`.
- **Zero network telemetry:** All indexing, ranking, MCP serving, and hook execution run 100% locally. Optional dense embeddings only make HTTP requests when explicitly configured.

## 2. Deterministic 4-Tier Root Resolution

Roots resolve in strict precedence order (highest tier wins):

| Priority | Source | Behavior |
| --- | --- | --- |
| **1** | `--roots dir1,dir2` | Explicit CLI flag; overrides all lower tiers. |
| **2** | `SKILLPICK_ROOTS` | Environment variable (`:` / `,` separated on Unix, `;` / `,` on Windows); overrides config files. |
| **3** | `.skillpick.json` & `~/.config/skillpick/config.json` | Optional JSON (`XDG_CONFIG_HOME` honored). Project roots merge ahead of user roots; standard defaults included only when `"include_standard_roots": true`. |
| **4** | Standard open & owned defaults | Existing `./.agents/skills`, `~/.agents/skills`, and `~/.skillpick/skills` directories only. |

Inside tier 3, `min_score` resolves independently: `--min-score` flag > `.skillpick.json` > `~/.config/skillpick/config.json` > default `0.22`.

## 3. Trust-Scoped Symlink Confinement

Cloned repositories and home-directory dotfile links have different threat models, so `skillpick` handles symlinks by root trust level:

- **Strict roots (`./.agents/skills`, `.skillpick.json`, `--roots`, `SKILLPICK_ROOTS`, `~/.config/skillpick/config.json`):**
  Every symlinked directory and `SKILL.md` target is resolved with `filepath.EvalSymlinks` before reading. Any target outside all registered roots is **rejected** and logged in `skillpick doctor` under `Skipped out-of-bounds symlinks`. Symlinks from one registered root into *another* explicitly registered root are allowed and deduplicated.
- **User-home standard roots (`~/.agents/skills`, `~/.skillpick/skills`):**
  Top-level (`depth = 0`) symlinked skill folders placed by the user (e.g. managed by dotfiles tools) **are allowed**, while every `SKILL.md` and subdirectory inside that linked skill remains strictly confined inside that skill's target boundary.

All `SKILL.md` `references/`, `scripts/`, and `assets/` reads via `skillpick load` or MCP `load_skill` additionally verify `filepath.EvalSymlinks` containment inside that skill directory and return `ErrPathEscape` on any traversal attempt.

## 4. Duplicate Names: First Root Wins + Direct Shadowed Loading

When two distinct physical directories define the same skill `name` across registered roots:

1. **First-registered root wins** (for example `project` overrides `user`, `PATH`-style).
2. **`search`, `hook`, MCP `search_skills`, and `load <name>` only surface the winning copy** — eliminating conflicting instructions, wasted top-3 slots, and LLM retry loops.
3. **Full transparency:** `skillpick doctor` lists every overridden skill under `Shadowed skills` with both paths and scopes.
4. **Direct override inspection:** Passing an exact `SKILL.md` path or skill directory to `skillpick load <path>` or MCP `load_skill(path=...)` loads a shadowed copy cleanly without narrowing `--roots`.
