# Getting Started

This guide takes you from zero to a working setup in under two minutes.

## 1. Install `skillpick`

=== "Prebuilt Binary (Recommended)"

    Download the archive for your OS and architecture (`linux`, `darwin`, `windows` for `amd64` / `arm64`) from [GitHub Releases](https://github.com/th2zz/skillpick/releases/latest), extract `skillpick`, and place it on your `PATH`.

=== "Build from Source (Go 1.24+)"

    ```bash
    go install github.com/th2zz/skillpick/cmd/skillpick@latest
    ```

Verify installation:

```bash
skillpick version
```

## 2. Inspect and Search Your Local Skills

If your skills already live in `./.agents/skills`, `~/.agents/skills`, or `~/.skillpick/skills`, no config file is needed:

```bash
skillpick doctor
skillpick search "fix failing playwright e2e test"
```

### Registering Custom Skill Vaults (`init`)

If your skills live in custom folders (for example a shared vault or disabled skill packs), register them once with `skillpick init`:

```bash
skillpick init --roots ~/my-skills,~/skill-packs
skillpick doctor
```

Use `--project` to write `./.skillpick.json` for a single repository instead of `~/.config/skillpick/config.json`:

```bash
skillpick init --project --roots ./team-skills
```

!!! info "Idempotent `PATH`-like root precedence"
    Running `skillpick init --roots` multiple times is safe and merges left-to-right like `PATH` or `PYTHONPATH`:

    - Repeating the same directory is a clean no-op (`Already configured`).
    - Adding a subfolder already walked within `maxDepth = 4` by an earlier root skips the subfolder cleanly.
    - Adding a subfolder first and its parent later keeps `[subfolder, parent]` so the subfolder keeps higher priority.
    - Pass `--force` only when you want to reset and overwrite the config from scratch.
    - Passing custom `--roots` disables standard defaults unless you also pass `--include-standard`.

## 3. Connect Your Coding Agent (`setup`)

Run `skillpick setup` for your harness (`claude`, `codex`, `cursor`, `antigravity`). `skillpick setup` is **strictly read-only**: it prints the snippet and target file path without editing your harness configs on disk.

Pick **one** delivery mode:

- **Hook mode (`--mode hook`) — automatic hints:** Checks every prompt in `<1 ms` and attaches the top 1–3 matching `SKILL.md` paths (or emits a clean no-op on general chat). Keeps static system-prompt prefix caching intact.
- **MCP mode (`--mode mcp`) — on-demand tools:** Exposes `search_skills` and `load_skill` tools so the agent discovers and loads skills only when needed.

```bash
# Example: Claude Code hook mode
skillpick setup --harness claude --mode hook

# Example: Claude Code MCP mode
skillpick setup --harness claude --mode mcp
```

Paste the printed JSON/TOML block into the file path shown, then restart your coding agent.

## 4. Tell Your Agent When to Use `skillpick`

Choose **one** of these two options (do not add both):

=== "Option A: Paste into AGENTS.md / CLAUDE.md (Printed by setup)"

    Use the snippet matching your integration mode:

    **For MCP mode:**

    ```markdown
    ## Skills (`skillpick`)
    - When a task enters a domain or workflow not covered by loaded skills, call `search_skills` with the task and `cwd`.
    - If a relevant skill matches, call `load_skill` before acting. If it abstains, continue normally without retrying.
    ```

    **For Hook mode:**

    ```markdown
    ## Skills (skillpick)
    - When a `[skillpick]` prompt hint lists a relevant local skill, read its `SKILL.md` before acting.
    - If the task pivots mid-turn to a domain not covered by loaded skills, run `skillpick search "<task>" --cwd "<repo>"` and read the matched `SKILL.md`.
    ```

=== "Option B: Install the ~90-Token Meta-Skill"

    If you prefer not to edit `AGENTS.md`, install the compact meta-skill into a skills folder scanned by your agent:

    ```bash
    skillpick install-meta-skill --target ~/.agents/skills
    ```
