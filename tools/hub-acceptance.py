#!/usr/bin/env python3
"""Exercise actual OmniSub and Shadowsocks connections against isolated fixtures."""
import base64
import hashlib
import http.cookiejar
import http.server
import json
import os
import pathlib
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[1]
BINARY = pathlib.Path(os.getenv("HUB_BINARY", ROOT / ".local/hub")).resolve()
ENGINE = os.getenv("HUB_MIHOMO", "mihomo")
PASSWORD = "fixture only password 12345"


def port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def stop(p):
    p.terminate()
    try:
        p.wait(15)
    except subprocess.TimeoutExpired:
        p.kill()
        p.wait()


def wait_tcp(p, host, port_nr):
    for _ in range(100):
        if p.poll() is not None:
            raise RuntimeError("subprocess exited during startup")
        try:
            with socket.create_connection((host, port_nr), .1):
                return
        except OSError:
            time.sleep(.1)
    raise RuntimeError("subprocess did not listen")


def acceptance(work):
    ss_port_a, ss_port_b, hub_port = port(), port(), port()
    counters = {"via": 0, "failed": False, "replace": False}
    ruleset = b"payload:\n  - DOMAIN-SUFFIX,example.net\n"
    def sub(port_nr, secret):
        auth = base64.urlsafe_b64encode(("aes-128-gcm:" + secret).encode()).decode().rstrip("=")
        return f"ss://{auth}@127.0.0.1:{port_nr}#Same-name".encode()

    class Fixture(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_GET(self):
            status = 200
            if self.path == "/a":
                body = sub(ss_port_a, "fixture-only-wrong" if counters["replace"] else "fixture-only-a")
            elif self.path == "/b":
                if counters["failed"]:
                    status, body = 502, b"upstream failed"
                else:
                    body = base64.b64encode(sub(ss_port_b, "fixture-only-b"))
            elif self.path == "/rules":
                body = ruleset
            elif self.path == "/trace":
                counters["via"] += 1
                body = b"loc=ZZ\n"
            else:
                status, body = 404, b"not found"
            self.send_response(status)
            self.end_headers()
            self.wfile.write(body)

    fixture = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
    threading.Thread(target=fixture.serve_forever, daemon=True).start()
    fixture_origin = "http://127.0.0.1:" + str(fixture.server_port)
    origin = f"http://127.0.0.1:{hub_port}"
    probe_config = work / "fixtures.yaml"
    probe_config.write_text(f"""
log-level: silent
listeners:
  - name: a
    type: shadowsocks
    listen: 127.0.0.1
    port: {ss_port_a}
    cipher: aes-128-gcm
    password: fixture-only-a
  - name: b
    type: shadowsocks
    listen: 127.0.0.1
    port: {ss_port_b}
    cipher: aes-128-gcm
    password: fixture-only-b
rules: ['MATCH,DIRECT']
""")
    data = work / "state"
    env = {**os.environ, "HUB_DATA": str(data), "HUB_PUBLIC": origin,
           "HUB_LISTEN": f"127.0.0.1:{hub_port}", "HUB_WEB": str(ROOT / "apps/web/dist"),
           "HUB_TEST_LOOPBACK": "1", "HUB_TEST_DISABLE_SCHEDULE": "1", "HUB_PROBE_URL": fixture_origin + "/trace",
           "HUB_MIHOMO": ENGINE}
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def request(path, method="GET", payload=None, expected=200, anon=False, headers=None, raw=False):
        req = urllib.request.Request(path if path.startswith("http") else origin + path, method=method,
                                     data=None if payload is None else json.dumps(payload).encode(),
                                     headers={"Origin": origin, "Content-Type": "application/json", **(headers or {})})
        try:
            response = (urllib.request.urlopen if anon else opener.open)(req, timeout=45)
        except urllib.error.HTTPError as err:
            response = err
        with response:
            data = response.read()
            assert response.code == expected, (method, path.split("/")[1:3], expected, response.code,
                                                data.decode() if path.startswith("/api/") else "")
            if raw:
                return data, response.headers
            return json.loads(data) if data else None

    def dashboard():
        return request("/api/dashboard")

    def run_hub(hubenv):
        path = work / "hub.log"
        with path.open("ab") as f:
            proc = subprocess.Popen([BINARY], env=hubenv, stderr=f)
        try:
            wait_tcp(proc, "127.0.0.1", hub_port)
        except Exception:
            stop(proc)
            raise
        return proc

    engine = subprocess.Popen([ENGINE, "-d", work, "-f", probe_config], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    processes = [engine]
    try:
        wait_tcp(engine, "127.0.0.1", ss_port_a)
        wait_tcp(engine, "127.0.0.1", ss_port_b)
        token = subprocess.check_output([BINARY, "bootstrap"], env=env, text=True).strip()
        hub = run_hub(env)
        processes.append(hub)
        assert b"MagicHub" in request("/", raw=True)[0]
        request("/api/dashboard", expected=401, anon=True)
        request("/api/login", "POST", {"Password": PASSWORD, "Token": token}, expected=403, headers={"Origin": "http://example.invalid"})
        request("/api/login", "POST", {"Password": PASSWORD, "Token": token})
        a, b = [request("/api/sources", "POST", {"Name": f"来源 {suffix}", "Kind": "subscription",
                                               "Input": fixture_origin + "/" + suffix}, expected=201)["ID"] for suffix in ("a", "b")]
        for source in (a,b):
            request(f"/api/sources/{source}/sync", "POST")
        nodes = dashboard()["Nodes"]
        assert len(nodes) == 2 and nodes[0]["ID"] != nodes[1]["ID"] and nodes[0]["Name"] == nodes[1]["Name"]
        assert all(n["Reason"] for n in nodes)
        request("/api/probe", "POST", {"Budget": 4})
        nodes = dashboard()["Nodes"]
        assert all(not n["Reason"] and n["Evidence"]["ExitRegion"] == "ZZ" for n in nodes), nodes
        assert counters["via"] >= 3
        counters["failed"] = True
        request(f"/api/sources/{b}/sync", "POST", expected=422)
        assert len(dashboard()["Nodes"]) == 2
        nodes_channel = request("/api/channels", "POST", {"Preset": "openclash"})
        assert request("/api/channels", "POST", {"Preset": "openclash"})["URL"] == nodes_channel["URL"]
        nodes_body, headers = request(nodes_channel["URL"], raw=True, anon=True)
        assert nodes_body.startswith(b"proxies:") and nodes_body.count(b"Same-name") == 2
        assert b"proxy-groups" not in nodes_body and b"rules:" not in nodes_body
        assert headers["Cache-Control"] == "private, no-store"
        request(nodes_channel["URL"], raw=True, anon=True, headers={"If-None-Match": headers["ETag"]}, expected=304)
        for target in ("stash", "linux", "android", "windows"):
            c = request("/api/channels", "POST", {"Preset": target})
            body, _ = request(c["URL"], raw=True, anon=True)
            assert b"proxy-groups:" in body and b"MATCH,PROXY" in body and b"DIRECT" not in body
            if target == "linux":
                assert b"allow-lan: false" in body and b"bind-address: 127.0.0.1" in body
                p = work / "linux.yaml"
                p.write_bytes(body)
                subprocess.run([ENGINE, "-t", "-f", p], check=True, capture_output=True)
        stash = request("/api/channels", "POST", {"Preset": "stash", "Name": "independent"})
        base = request(f"/api/channels/{stash['ID']}/versions")[0]["ID"]
        request("/api/rules", "PUT", {"Rules": [
            {"Kind": "DOMAIN", "Value": "www.example.com", "Policy": "REJECT"},
            {"Kind": "DOMAIN-SUFFIX", "Value": "example.com", "Policy": "DIRECT"},
        ]})
        hit = request("/api/explain?host=www.example.com")
        assert hit["Layer"] == "私有" and hit["Action"] == "REJECT"
        request("/api/rulesets", "POST", {"Name":"Fixture","URL":fixture_origin + "/rules",
                "SHA256":"0"*64,"License":"Fixture","Policy":"PROXY"}, expected=422)
        request("/api/rulesets", "POST", {"Name":"Fixture","URL":fixture_origin + "/rules",
                "SHA256": hashlib.sha256(ruleset).hexdigest(),"License":"Fixture","Policy":"PROXY"})
        body, _ = request(stash["URL"], raw=True, anon=True)
        resource = next(line.split("url: ", 1)[1].strip() for line in body.decode().splitlines() if "url: " in line and "/rules/" in line)
        assert b"DOMAIN-SUFFIX,example.net" in request(resource, raw=True, anon=True)[0]
        request(resource.replace("/rules/", "/rules/invalid-"), raw=True, anon=True, expected=404)
        request(f"/api/channels/{stash['ID']}/rollback", "POST", {"Version": base})
        assert b"rule-providers" not in request(stash["URL"], raw=True, anon=True)[0]
        request(f"/api/channels/{stash['ID']}/versions/{base}", "DELETE")
        request(f"/api/channels/{stash['ID']}/rollback", "POST", {"Version": base}, expected=400)
        agent_token = request("/api/agent-token", "POST")["Token"]
        agent = request("/agent/v1/status", anon=True, headers={"Authorization": "Bearer " + agent_token})
        assert "Channels" not in agent and "fixture-only" not in json.dumps(agent)
        snapshot = work / "backup.sqlite"
        subprocess.run([BINARY, "backup", snapshot], env=env, check=True)
        request(f"/api/channels/{stash['ID']}", "DELETE")
        request(stash["URL"], raw=True, anon=True, expected=404)
        request(resource, raw=True, anon=True, expected=404)
        counters["replace"] = True
        request(f"/api/sources/{a}/sync", "POST")
        revised = next(n for n in dashboard()["Nodes"] if n["Source"] == a)
        assert revised["Reason"] and not revised["Evidence"]["Status"]
        assert b"fixture-only-b" in request(nodes_channel["URL"], raw=True, anon=True)[0]
        assert b"fixture-only-a" not in request(nodes_channel["URL"], raw=True, anon=True)[0]
        stop(hub)
        processes.remove(hub)
        hub = run_hub(env)
        processes.append(hub)
        request("/api/dashboard", expected=401, anon=True)
        request("/api/login", "POST", {"Password": PASSWORD})
        assert len(dashboard()["Nodes"]) == 2
        request(stash["URL"], raw=True, anon=True, expected=404)
        stop(hub)
        processes.remove(hub)
        restored = work / "restored"
        restored.mkdir(mode=0o700)
        (restored / "key").write_bytes((data / "key").read_bytes())
        (restored / "key").chmod(0o600)
        env["HUB_DATA"] = str(restored)
        subprocess.run([BINARY, "restore", snapshot], env=env, check=True)
        hub = run_hub(env)
        processes.append(hub)
        request("/api/login", "POST", {"Password": PASSWORD})
        assert not dashboard()["Nodes"] and not dashboard()["Sources"] and dashboard()["Rules"]
        request(stash["URL"], raw=True, anon=True, expected=404)
        request(nodes_channel["URL"], raw=True, anon=True, expected=404)
        request("/agent/v1/status", anon=True, headers={"Authorization": "Bearer " + agent_token}, expected=404)
        print("PASS: login, two sources / same names, actual Shadowsocks fetch, failed sync, all outputs, rules, rollback, revocation, restart, isolated restore")
    finally:
        for proc in reversed(processes):
            stop(proc)
        fixture.shutdown()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="magichub-acceptance-") as tmp:
        acceptance(pathlib.Path(tmp))
