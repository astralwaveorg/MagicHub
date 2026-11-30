"""Cheap repository checks: local links, image resources, front-end syntax. No remote requests."""
import html.parser
from pathlib import Path
import re
import shutil
import subprocess
import sys
from urllib.parse import unquote, urlsplit
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parents[1]
errors = []


def local_link(src, href):
    parsed = urlsplit(href)
    if parsed.scheme or parsed.netloc or not parsed.path:
        return
    path = (src.parent / unquote(parsed.path)).resolve()
    if ROOT not in (path, *path.parents) or not path.exists():
        errors.append(f"{src.relative_to(ROOT)}: 链接不存在 {href}")


class Refs(html.parser.HTMLParser):
    def handle_starttag(self, tag, attrs):
        for k, v in attrs:
            if k in ("src", "href") and v:
                local_link(ROOT / "preview/index.html", v)


pages = list(ROOT.glob("*.md")) + list((ROOT / "docs").rglob("*.md"))
for src in pages:
    content = src.read_text(encoding="utf-8")
    for href in re.findall(r"\]\(([^()\s]+)\)", content):
        local_link(src, href)
    for href in re.findall(r'(?:src|srcset)="([^"]+)"', content):
        local_link(src, href)
Refs().feed((ROOT / "preview/index.html").read_text(encoding="utf-8"))
for svg in (ROOT / "brand").glob("*.svg"):
    ET.parse(svg)
node = shutil.which("node")
if not node:
    errors.append("缺少 Node.js：请安装受支持的 Node.js 以执行 JS 语法检查")
else:
    for js in (ROOT / "preview").glob("*.js"):
        subprocess.run([node, "--check", str(js)], check=True)
if errors:
    sys.exit("\n".join(errors))
print(f"OK · {len(pages)} 份 Markdown · 本地链接与预览资源 · SVG · JavaScript")
