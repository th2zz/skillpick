# Integrations (MCP & Prompt Hooks)

`skillpick` supports two progressive-delivery protocols across `claude`, `codex`, `cursor`, and `antigravity`. Use `skillpick setup --harness <name> --mode <mcp|hook>` to print the exact configuration block for your setup.

---

## 1. Stdio MCP Server (`skillpick mcp`)

Start command: `skillpick mcp [--roots dir1,dir2] [--min-score float]`

Implements JSON-RPC 2.0 over newline-delimited stdin/stdout (`initialize`, `ping`, `tools/list`, `tools/call`).

### Exposed Tools

| Tool | Required Inputs | Optional Inputs | Behavior |
| --- | --- | --- | --- |
| `search_skills` | `query` (string) | `cwd` (string), `limit` (integer, default `3`) | Ranks matching skills with `score`, `scope`, `source`, `path`, and `resources`; returns explicit abstention text when below threshold. |
| `load_skill` | `name` or `path` | `resource` (string) | Loads Level-2 `SKILL.md` body, or a Level-3 file inside `references/`, `scripts/`, or `assets/` after `EvalSymlinks` confinement. Supports exact path loading of shadowed copies. |

### Example Claude Code / Cursor MCP Config

```json
{
  "mcpServers": {
    "skillpick": {
      "command": "skillpick",
      "args": ["mcp"]
    }
  }
}
```

For Codex (`~/.codex/config.toml`), `skillpick setup --harness codex --mode mcp` outputs native TOML:

```toml
[mcp_servers.skillpick]
command = "skillpick"
args = ["mcp"]
```

---

## 2. Trailing-Turn Prompt Hooks (`skillpick hook`)

Prompt hooks inspect each user message on stdin and emit a small trailing-turn hint block **only** when a relevant skill scores above the abstention threshold. Static system prompts are never rewritten, so model **prompt-prefix caches remain intact**.

When no skill matches (or on malformed/empty stdin), `skillpick hook` emits a clean no-op response (`{}` for Claude/Codex/Antigravity, `{"continue":true}` for Cursor).

### Input Fields Accepted on Stdin

`prompt`, `user_prompt`, or `lastUserInput`, plus optional `cwd`.

### Harness Output Contracts

| Harness | Command | Match Output | Abstain Output |
| --- | --- | --- | --- |
| `claude` / `codex` | `skillpick hook --harness claude` | `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"..."}}` | `{}` |
| `cursor` | `skillpick hook --harness cursor` | `{"continue":true,"additionalContext":"..."}` | `{"continue":true}` |
| `antigravity` | `skillpick hook --harness antigravity` | `{"injectSteps":[{"systemMessage":{"systemMessage":"..."}}],"terminationBehavior":""}` | `{}` |

---

## 3. Agent Instructions (`AGENTS.md` vs. Meta-Skill)

To teach an agent *when* to call `skillpick` instead of guessing or relying solely on always-on catalogs, use **either**:

1. The mode-specific 2-line rule printed by `skillpick setup` inside your `AGENTS.md` / `CLAUDE.md`, **or**
2. The compact `skillpick` meta-skill installed via `skillpick install-meta-skill --target <skills-dir>`.

Using one keeps token overhead near zero while giving clear fallback behavior when `skillpick` abstains.
