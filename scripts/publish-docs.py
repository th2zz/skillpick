#!/usr/bin/env python3
"""Build and publish versioned MkDocs Material docs (1 latest minor/patch per major version)."""

from __future__ import annotations

import argparse
import html
import json
import os
import re
import shlex
import shutil
import subprocess
import tempfile
from pathlib import Path

SEMVER_RE = re.compile(r"^v?(\d+)\.(\d+)\.(\d+)$")
TITLE_SEMVER_RE = re.compile(r"\bv?(\d+)\.(\d+)\.(\d+)\b")
BUCKET_RE = re.compile(r"^v(\d+)$")


def parse_semver(raw: str) -> tuple[int, int, int]:
    """Parse vMAJOR.MINOR.PATCH into an integer tuple."""
    match = SEMVER_RE.match(raw.strip())
    if not match:
        raise ValueError(f"invalid SemVer version {raw!r}; expected vMAJOR.MINOR.PATCH")
    return int(match.group(1)), int(match.group(2)), int(match.group(3))


def major_bucket(ver: tuple[int, int, int]) -> str:
    """Return major bucket directory name (e.g. 'v0')."""
    return f"v{ver[0]}"


def bucket_num(bucket: str) -> int:
    """Extract numeric major version from bucket name."""
    match = BUCKET_RE.match(bucket.strip())
    return int(match.group(1)) if match else -1


def parse_existing_semver(entry: dict) -> tuple[int, int, int]:
    """Extract existing SemVer from a versions.json entry title or version."""
    title = str(entry.get("title", ""))
    match = TITLE_SEMVER_RE.search(title)
    if match:
        return int(match.group(1)), int(match.group(2)), int(match.group(3))
    maj = bucket_num(str(entry.get("version", "")))
    return (max(maj, 0), 0, 0)


def load_versions(path: Path) -> list[dict]:
    """Load existing versions.json list or return empty list when missing."""
    if not path.exists():
        return []
    raw = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(raw, list):
        raise ValueError(f"expected JSON array in {path}")
    return [item for item in raw if isinstance(item, dict) and item.get("version")]


def merge_versions(
    existing: list[dict],
    incoming: tuple[int, int, int],
    force: bool = False,
) -> list[dict]:
    """Upsert incoming SemVer into its major bucket, refusing downgrades unless force=True."""
    bucket = major_bucket(incoming)
    title = f"{bucket} (v{incoming[0]}.{incoming[1]}.{incoming[2]})"

    by_bucket: dict[str, dict] = {}
    for entry in existing:
        ver_key = str(entry["version"])
        by_bucket[ver_key] = {
            "version": ver_key,
            "title": str(entry.get("title", ver_key)),
            "aliases": [],
        }

    if bucket in by_bucket and not force:
        prev = parse_existing_semver(by_bucket[bucket])
        if incoming < prev:
            raise ValueError(
                f"refusing to downgrade {bucket} from v{prev[0]}.{prev[1]}.{prev[2]} "
                f"to v{incoming[0]}.{incoming[1]}.{incoming[2]} without --force"
            )

    by_bucket[bucket] = {"version": bucket, "title": title, "aliases": []}

    ordered = sorted(
        by_bucket.values(),
        key=lambda item: bucket_num(item["version"]),
        reverse=True,
    )
    if ordered:
        ordered[0]["aliases"] = ["latest"]
    return ordered


def resolve_mkdocs_cmd(explicit: str) -> list[str]:
    """Locate mkdocs or uvx fallback command."""
    if explicit.strip():
        return shlex.split(explicit)
    if shutil.which("mkdocs"):
        return ["mkdocs"]
    if shutil.which("uvx"):
        return ["uvx", "--with", "mkdocs-material", "mkdocs"]
    raise RuntimeError("neither mkdocs nor uvx found on PATH")


def render_temp_config(
    src_config: Path,
    docs_dir: Path,
    site_url: str,
) -> str:
    """Create mkdocs.yml text overriding site_url and docs_dir cleanly."""
    lines = src_config.read_text(encoding="utf-8").splitlines()
    out: list[str] = []
    replaced_url = False
    replaced_docs = False
    for line in lines:
        if line.startswith("site_url:"):
            out.append(f"site_url: {site_url}")
            replaced_url = True
        elif line.startswith("docs_dir:"):
            out.append(f"docs_dir: {docs_dir}")
            replaced_docs = True
        else:
            out.append(line)
    if not replaced_url:
        out.append(f"site_url: {site_url}")
    if not replaced_docs:
        out.append(f"docs_dir: {docs_dir}")
    return "\n".join(out) + "\n"


def write_redirect_html(dest: Path, target: str, heading: str) -> None:
    """Write a minimal static redirect page."""
    dest.parent.mkdir(parents=True, exist_ok=True)
    esc_target = html.escape(target, quote=True)
    esc_head = html.escape(heading)
    dest.write_text(
        f"""<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>{esc_head}</title>
  <meta http-equiv="refresh" content="0; url={esc_target}">
  <link rel="canonical" href="{esc_target}">
  <script>window.location.replace({json.dumps(target)});</script>
</head>
<body>
  <p>Redirecting to <a href="{esc_target}">{esc_target}</a>...</p>
</body>
</html>
""",
        encoding="utf-8",
    )


def discover_doc_projects(pages_dir: Path) -> list[dict[str, str]]:
    """Find published documentation subpaths under pages_dir."""
    projects: list[dict[str, str]] = []
    if not pages_dir.exists():
        return projects
    for entry in sorted(pages_dir.iterdir(), key=lambda p: p.name):
        if not entry.is_dir() or entry.name.startswith("."):
            continue
        versions_file = entry / "versions.json"
        if versions_file.exists():
            versions = load_versions(versions_file)
            latest_label = str(versions[0].get("title", "latest")) if versions else "docs"
            projects.append({"name": entry.name, "latest": latest_label})
        elif (entry / "index.html").exists():
            projects.append({"name": entry.name, "latest": "docs"})
    return projects


def render_root_portal(pages_dir: Path) -> None:
    """Write clean GitHub Pages root index.html, 404.html, and .nojekyll."""
    (pages_dir / ".nojekyll").write_text("", encoding="utf-8")
    projects = discover_doc_projects(pages_dir)

    cards = "\n".join(
        f'      <li><a href="./{html.escape(p["name"])}/"><strong>{html.escape(p["name"])}</strong> '
        f'<span>({html.escape(p["latest"])})</span></a></li>'
        for p in projects
    )
    if not cards:
        cards = "      <li>No documentation projects published yet.</li>"

    page_html = f"""<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>th2zz — Project Documentation</title>
  <style>
    :root {{ color-scheme: light dark; font-family: system-ui, -apple-system, sans-serif; }}
    body {{ max-width: 44rem; margin: 4rem auto; padding: 0 1.25rem; line-height: 1.6; }}
    h1 {{ margin-bottom: 0.25rem; }}
    p.sub {{ opacity: 0.78; margin-top: 0; }}
    ul {{ list-style: none; padding: 0; margin-top: 2rem; }}
    li {{ border: 1px solid color-mix(in srgb, currentColor 20%, transparent); border-radius: 10px; margin-bottom: 0.75rem; }}
    a {{ display: flex; justify-content: space-between; align-items: center; padding: 0.9rem 1.1rem; text-decoration: none; color: inherit; }}
    a:hover {{ background: color-mix(in srgb, currentColor 6%, transparent); }}
    span {{ opacity: 0.75; font-size: 0.92rem; }}
    footer {{ margin-top: 3rem; opacity: 0.7; font-size: 0.9rem; }}
  </style>
</head>
<body>
  <h1>th2zz Documentation</h1>
  <p class="sub">Documentation hub for open-source developer tools by <a style="display:inline;padding:0;text-decoration:underline" href="https://github.com/th2zz">th2zz</a>.</p>
  <ul>
{cards}
  </ul>
  <footer>Source docs live alongside each project's repository under <code>docs/</code>.</footer>
</body>
</html>
"""
    (pages_dir / "index.html").write_text(page_html, encoding="utf-8")
    (pages_dir / "404.html").write_text(
        """<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Page Not Found — th2zz Docs</title>
  <style>
    :root { color-scheme: light dark; font-family: system-ui, -apple-system, sans-serif; }
    body { max-width: 40rem; margin: 4rem auto; padding: 0 1.25rem; line-height: 1.6; }
  </style>
</head>
<body>
  <h1>404 — Page Not Found</h1>
  <p>This documentation path does not exist. Visit <a href="/">the documentation index</a> or <a href="/skillpick/">skillpick docs</a>.</p>
</body>
</html>
""",
        encoding="utf-8",
    )


def publish(
    repo_root: Path,
    pages_dir: Path,
    version_str: str,
    project: str,
    site_base: str,
    mkdocs_cmd_raw: str,
    force: bool,
    push: bool,
) -> list[dict]:
    """Build docs for version_str into pages_dir/project/v<MAJOR>/ and update metadata."""
    sem = parse_semver(version_str)
    bucket = major_bucket(sem)

    project_dir = pages_dir / project
    versions_path = project_dir / "versions.json"
    existing = load_versions(versions_path)
    updated_versions = merge_versions(existing, sem, force=force)
    latest_bucket = updated_versions[0]["version"]

    mkdocs_cmd = resolve_mkdocs_cmd(mkdocs_cmd_raw)
    src_cfg = repo_root / "mkdocs.yml"
    docs_dir = repo_root / "docs"
    if not src_cfg.exists() or not docs_dir.is_dir():
        raise FileNotFoundError(f"expected mkdocs.yml and docs/ under {repo_root}")

    site_url = f"{site_base.rstrip('/')}/{project}/{bucket}/"
    dest_dir = project_dir / bucket
    dest_dir.parent.mkdir(parents=True, exist_ok=True)

    with tempfile.TemporaryDirectory() as tmp:
        tmp_cfg = Path(tmp) / "mkdocs.yml"
        tmp_cfg.write_text(render_temp_config(src_cfg, docs_dir, site_url), encoding="utf-8")
        cmd = [*mkdocs_cmd, "build", "--strict", "--clean", "-f", str(tmp_cfg), "-d", str(dest_dir)]
        subprocess.run(cmd, check=True, cwd=repo_root)

    versions_path.write_text(json.dumps(updated_versions, indent=2) + "\n", encoding="utf-8")
    write_redirect_html(project_dir / "index.html", f"./{latest_bucket}/", f"{project} documentation")
    write_redirect_html(
        project_dir / "latest" / "index.html",
        f"../{latest_bucket}/",
        f"{project} latest documentation",
    )
    render_root_portal(pages_dir)

    if push:
        subprocess.run(["git", "-C", str(pages_dir), "add", "-A"], check=True)
        diff = subprocess.run(["git", "-C", str(pages_dir), "diff", "--cached", "--quiet"])
        if diff.returncode != 0:
            commit_msg = f"docs({project}): publish {bucket} (v{sem[0]}.{sem[1]}.{sem[2]})"
            subprocess.run(["git", "-C", str(pages_dir), "commit", "-m", commit_msg], check=True)
            subprocess.run(["git", "-C", str(pages_dir), "push", "origin", "HEAD"], check=True)

    return updated_versions


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Publish versioned skillpick documentation.")
    parser.add_argument("--version", required=True, help="Release tag (e.g. v0.1.3)")
    parser.add_argument("--pages-dir", required=True, type=Path, help="Checkout of th2zz.github.io")
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parent.parent)
    parser.add_argument("--project", default="skillpick", help="Subpath under GitHub Pages root")
    parser.add_argument("--site-base", default="https://th2zz.github.io", help="Base Pages URL")
    parser.add_argument("--mkdocs-cmd", default="", help="Override mkdocs command")
    parser.add_argument("--force", action="store_true", help="Allow downgrading existing major version")
    parser.add_argument("--push", action="store_true", help="Commit and push pages-dir after building")
    args = parser.parse_args(argv)

    versions = publish(
        repo_root=args.repo_root.resolve(),
        pages_dir=args.pages_dir.resolve(),
        version_str=args.version,
        project=args.project,
        site_base=args.site_base,
        mkdocs_cmd_raw=args.mkdocs_cmd,
        force=args.force,
        push=args.push,
    )
    print("Published docs versions:", json.dumps(versions))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
