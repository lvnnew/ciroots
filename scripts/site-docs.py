#!/usr/bin/env python3
"""Render docs/*.md into site/docs/*.html with shared chrome (no external CDN)."""
from __future__ import annotations

import html
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs"
OUT = ROOT / "site" / "docs"

SKIP = {"demo.tape"}


def md_to_html(text: str) -> str:
    # Prefer mistune/markdown if present; else a small subset converter.
    try:
        import markdown  # type: ignore

        return markdown.markdown(
            text,
            extensions=["fenced_code", "tables", "toc", "sane_lists"],
        )
    except Exception:
        pass
    return _fallback_md(text)


def _fallback_md(text: str) -> str:
    lines = text.replace("\r\n", "\n").split("\n")
    out: list[str] = []
    i = 0
    in_code = False
    code_lang = ""
    para: list[str] = []
    list_buf: list[str] = []

    def flush_para() -> None:
        nonlocal para
        if para:
            out.append("<p>" + " ".join(para) + "</p>")
            para = []

    def flush_list() -> None:
        nonlocal list_buf
        if list_buf:
            out.append("<ul>" + "".join(f"<li>{x}</li>" for x in list_buf) + "</ul>")
            list_buf = []

    def inline(s: str) -> str:
        s = html.escape(s)
        s = re.sub(r"`([^`]+)`", r"<code>\1</code>", s)
        s = re.sub(r"\*\*([^*]+)\*\*", r"<strong>\1</strong>", s)
        s = re.sub(r"\[([^\]]+)\]\(([^)]+)\)", r'<a href="\2">\1</a>', s)
        return s

    while i < len(lines):
        line = lines[i]
        if line.startswith("```"):
            flush_para()
            flush_list()
            if not in_code:
                in_code = True
                code_lang = line[3:].strip()
                out.append(f'<pre><code class="language-{html.escape(code_lang)}">')
            else:
                in_code = False
                out.append("</code></pre>")
            i += 1
            continue
        if in_code:
            out.append(html.escape(line) + "\n")
            i += 1
            continue
        if not line.strip():
            flush_para()
            flush_list()
            i += 1
            continue
        if line.startswith("|") and i + 1 < len(lines) and re.match(r"^\|?\s*-+", lines[i + 1]):
            flush_para()
            flush_list()
            rows = []
            while i < len(lines) and lines[i].startswith("|"):
                if re.match(r"^\|?\s*-+", lines[i]):
                    i += 1
                    continue
                cells = [c.strip() for c in lines[i].strip("|").split("|")]
                rows.append(cells)
                i += 1
            if rows:
                out.append("<table><thead><tr>" + "".join(f"<th>{inline(c)}</th>" for c in rows[0]) + "</tr></thead><tbody>")
                for row in rows[1:]:
                    out.append("<tr>" + "".join(f"<td>{inline(c)}</td>" for c in row) + "</tr>")
                out.append("</tbody></table>")
            continue
        m = re.match(r"^(#{1,3})\s+(.*)$", line)
        if m:
            flush_para()
            flush_list()
            level = len(m.group(1))
            out.append(f"<h{level}>{inline(m.group(2))}</h{level}>")
            i += 1
            continue
        if re.match(r"^[-*]\s+", line):
            flush_para()
            list_buf.append(inline(re.sub(r"^[-*]\s+", "", line)))
            i += 1
            continue
        flush_list()
        para.append(inline(line.strip()))
        i += 1
    flush_para()
    flush_list()
    return "\n".join(out)


def rewrite_links(body: str) -> str:
    # Point sibling markdown links at rendered HTML pages.
    def repl(m: re.Match[str]) -> str:
        href = m.group(1)
        if href.endswith(".md") and "://" not in href and not href.startswith("/"):
            href = href[:-3] + ".html"
        elif href == "../CHANGELOG.md":
            href = "https://github.com/lvnnew/ciroots/blob/main/CHANGELOG.md"
        elif href.startswith("../"):
            href = "https://github.com/lvnnew/ciroots/blob/main/" + href[3:]
        return f'href="{href}"'

    return re.sub(r'href="([^"]+)"', repl, body)


TEMPLATE = """<!DOCTYPE html>
<html lang="en" data-theme="dark">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{title} — ciroots</title>
  <meta name="description" content="{desc}">
  <meta name="theme-color" content="#070b10">
  <link rel="icon" href="../brand/favicon.svg" type="image/svg+xml">
  <link rel="canonical" href="https://lvnnew.github.io/ciroots/docs/{slug}.html">
  <link rel="stylesheet" href="../styles.css">
</head>
<body>
  <a class="skip" href="#main">Skip to content</a>
  <header class="nav">
    <div class="wrap nav-inner">
      <a class="brand" href="../">
        <img src="../brand/logo.svg" width="32" height="32" alt="">
        <span>ciroots</span>
      </a>
      <nav aria-label="Primary">
        <ul class="nav-links">
          <li><a href="../#docs">Docs</a></li>
          <li><a href="../#install">Install</a></li>
          <li><a href="https://github.com/lvnnew/ciroots">GitHub</a></li>
        </ul>
      </nav>
      <div class="nav-actions">
        <button type="button" class="theme-btn" id="theme-toggle" aria-pressed="true" aria-label="Toggle color theme">Light</button>
      </div>
    </div>
  </header>
  <main id="main" class="doc-page">
    <div class="wrap">
      <p><a href="../">← ciroots</a></p>
      <article>
{body}
      </article>
    </div>
  </main>
  <footer class="footer">
    <div class="wrap footer-inner">
      <div><strong>ciroots</strong> · Apache-2.0</div>
      <p class="disclaimer">Not affiliated with GitLab.</p>
    </div>
  </footer>
  <script src="../app.js" defer></script>
</body>
</html>
"""


def main() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    for path in sorted(DOCS.glob("*.md")):
        if path.name in SKIP:
            continue
        raw = path.read_text(encoding="utf-8")
        title = path.stem.replace("-", " ").title()
        m = re.match(r"^#\s+(.+)$", raw, re.M)
        if m:
            title = m.group(1).strip()
        body = rewrite_links(md_to_html(raw))
        desc = f"ciroots documentation: {title}"
        html_out = TEMPLATE.format(
            title=html.escape(title),
            desc=html.escape(desc),
            slug=path.stem,
            body=body,
        )
        (OUT / f"{path.stem}.html").write_text(html_out, encoding="utf-8")
        print("wrote", OUT / f"{path.stem}.html")


if __name__ == "__main__":
    main()
