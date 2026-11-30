"""MagicHub's static design preview. Python 3.9+, standard library only."""
import argparse
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import shutil
import tempfile
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
FOLDERS = ("brand", "preview")
ENTRY = '<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>MagicHub</title><meta http-equiv="refresh" content="0;url=preview/"><a href="preview/">进入 MagicHub 设计预览</a></html>\n'


def stage(out):
    for folder in FOLDERS:
        src = ROOT / folder
        for f in sorted(src.rglob("*")):
            if f.is_symlink():
                raise ValueError(f"预览资源不能为符号链接: {f.name}")
            if f.is_file() and not any(x.startswith(".") for x in f.relative_to(ROOT).parts):
                dest = out / f.relative_to(ROOT)
                dest.parent.mkdir(exist_ok=True, parents=True)
                shutil.copyfile(f, dest)
    (out / "index.html").write_text(ENTRY, encoding="utf-8")


class Handler(SimpleHTTPRequestHandler):
    def list_directory(self, path):
        self.send_error(404)
        return None

    def end_headers(self):
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("Cache-Control", "no-cache")
        super().end_headers()

    def log_message(self, fmt, *args):
        # Only log the public path. Do not retain URL queries in test operator output.
        print(self.command, unquote(urlsplit(self.path).path).encode("unicode_escape").decode("ascii"), flush=True)


def main():
    ap = argparse.ArgumentParser(description="MagicHub 本地设计预览与静态打包")
    sub = ap.add_subparsers(dest="action", required=True)
    serve = sub.add_parser("serve", help="只向回环地址提供静态样例")
    serve.add_argument("--port", type=int, default=4173)
    sub.add_parser("build", help="构建 dist/site，供独立测试部署")
    args = ap.parse_args()
    if args.action == "build":
        out = ROOT / "dist" / "site"
        if out.exists():
            shutil.rmtree(out)
        out.mkdir(parents=True)
        stage(out)
        print(out)
        return
    # Only expose the brand and preview folders, not repository/private files.
    with tempfile.TemporaryDirectory(prefix="magichub-preview-") as path:
        stage(Path(path))
        with ThreadingHTTPServer(("127.0.0.1", args.port), partial(Handler, directory=path)) as server:
            print(f"MagicHub: http://127.0.0.1:{server.server_port}/preview/  (Ctrl+C 停止；修改后重启)", flush=True)
            try:
                server.serve_forever()
            except KeyboardInterrupt:
                pass


if __name__ == "__main__":
    main()
