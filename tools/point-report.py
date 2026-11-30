#!/usr/bin/env python3
"""Report a supplemental observation from an owner's second network."""
import argparse
import datetime
import getpass
import json
import subprocess
import urllib.parse
import urllib.request

p = argparse.ArgumentParser(description=__doc__)
p.add_argument("receipt_url", help="HTTPS URL issued in the MagicHub operations tab")
p.add_argument("--proxy", default="http://127.0.0.1:7890",
               help="Local proxy pinned to the chosen node. Do not use automatic selection.")
args = p.parse_args()
endpoint = urllib.parse.urlsplit(args.receipt_url)
proxy = urllib.parse.urlsplit(args.proxy)
if (endpoint.scheme != "https" or not endpoint.hostname or endpoint.username or endpoint.query or endpoint.fragment
        or not endpoint.path.startswith("/observe/")):
    p.error("expected the HTTPS observation address issued by MagicHub")
if (proxy.scheme not in ("http", "socks5h") or proxy.hostname not in ("127.0.0.1", "::1")
        or proxy.username or proxy.password or not proxy.port or proxy.path or proxy.query or proxy.fragment):
    p.error("--proxy must point to your credential-free loopback proxy")
token = getpass.getpass("Observation token: ")
trace = subprocess.run(
    ["curl", "--disable", "--noproxy", "", "--proxy", args.proxy, "--fail", "--silent",
     "--max-time", "10", "https://www.cloudflare.com/cdn-cgi/trace"],
    capture_output=True, check=False,
)
region = ""
if not trace.returncode and len(trace.stdout) <= 8192:
    for line in trace.stdout.decode("ascii", errors="replace").splitlines():
        k, _, v = line.partition("=")
        if k == "loc" and len(v) == 2 and v.isascii() and v.isalpha() and v.isupper():
            region = v
            break
data = json.dumps({
    "Region": region,
    "Reachable": bool(region),
    "At": datetime.datetime.now(datetime.timezone.utc).isoformat(),
}).encode()
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None
req = urllib.request.Request(args.receipt_url, data=data, method="POST",
                             headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"})
with urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect()).open(req, timeout=10) as resp:
    assert resp.status == 200
print("Report accepted. It is supplemental evidence and does not qualify a node for delivery.")
