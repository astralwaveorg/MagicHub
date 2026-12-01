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
PASSWORD = "a1b2c3"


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
    with socket.socket() as a_socket, socket.socket() as b_socket, socket.socket() as hub_socket:
        for sock in (a_socket,b_socket,hub_socket):
            sock.bind(("127.0.0.1",0))
        ss_port_a, ss_port_b, hub_port = [sock.getsockname()[1] for sock in (a_socket,b_socket,hub_socket)]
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
                body = b"\n".join([b"# source entries", body, body.replace(b"Same-name", b"Duplicate"), *[
                    f"vless://fixture-private@node.example:443?insecure=1#Test-{i}".encode() for i in range(1,10)]])
            elif self.path == "/b":
                if counters["failed"]:
                    status, body = 502, b"upstream failed"
                else:
                    body = base64.b64encode(sub(ss_port_b, "fixture-only-b"))
            elif self.path == "/rules":
                body = ruleset
            elif self.path == "/trace":
                counters["via"] += 1
                body = b"loc=ZZ\nip=1.1.1.1\n"
            else:
                status, body = 404, b"not found"
            self.send_response(status)
            self.end_headers()
            self.wfile.write(body)

    fixture = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
    threading.Thread(target=fixture.serve_forever, daemon=True).start()
    fixture_origin = "http://127.0.0.1:" + str(fixture.server_port)
    origin = f"http://127.0.0.1:{hub_port}"
    fixture_configs = []
    for name, port_nr in (("a", ss_port_a), ("b", ss_port_b)):
        probe_config = work / f"fixture-{name}.yaml"
        probe_config.write_text(f"""
log-level: silent
listeners:
  - name: {name}
    type: shadowsocks
    listen: 127.0.0.1
    port: {port_nr}
    cipher: aes-128-gcm
    password: fixture-only-{name}
rules: ['MATCH,DIRECT']
""")
        fixture_configs.append(probe_config)
    data = work / "state"
    env = {**os.environ, "HUB_DATA": str(data), "HUB_PUBLIC": origin,
           "HUB_LISTEN": f"127.0.0.1:{hub_port}", "HUB_WEB": os.getenv("HUB_TEST_WEB", str(ROOT / "apps/web/dist")),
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

    converter = os.getenv("HUB_OMNISUB", "http://127.0.0.1:42550")
    for _ in range(50):
        try:
            with urllib.request.urlopen(converter + "/healthz", timeout=1) as up:
                if up.status == 200:
                    break
        except OSError:
            time.sleep(.2)
    else:
        raise RuntimeError("OmniSub health check failed")
    processes = []
    try:
        for file, port_nr in zip(fixture_configs, (ss_port_a, ss_port_b)):
            home = work / file.stem
            home.mkdir()
            engine = subprocess.Popen([ENGINE, "-d", home, "-f", file],
                                      stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            processes.append(engine)
            wait_tcp(engine, "127.0.0.1", port_nr)
        token = subprocess.check_output([BINARY, "bootstrap"], env=env, text=True).strip()
        hub = run_hub(env)
        processes.append(hub)
        assert b"MagicHub" in request("/", raw=True)[0]
        request("/api/dashboard", expected=401, anon=True)
        request("/api/login", "POST", {"Password": PASSWORD, "Token": token}, expected=403, headers={"Origin": "http://example.invalid"})
        for invalid in ("a1234", "abcdef", "123456"):
            request("/api/login", "POST", {"Password": invalid, "Token": token}, expected=400)
        request("/api/login", "POST", {"Password": PASSWORD, "Token": token})
        a, b = [request("/api/sources", "POST", {"Name": f"来源 {suffix}", "Kind": "subscription",
                                               "Input": fixture_origin + "/" + suffix}, expected=201)["ID"] for suffix in ("a", "b")]
        for source in (a,b):
            request(f"/api/sources/{source}/sync", "POST")
        synced = next(s for s in dashboard()["Sources"] if s["ID"] == a)
        assert synced["Issues"]["来源内重复连接"] == [{"Position":2, "Name":"Duplicate", "Protocol":"ss", "SameAs":1}]
        assert {k:len(v) for k,v in synced["Issues"].items()} == synced["Excluded"]
        assert synced["Issues"]["节点要求跳过 TLS 证书校验"][-1]["Position"] == 11
        assert "fixture-private" not in json.dumps(synced)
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
        if os.getenv("HUB_BROWSER")=="1":
            subprocess.run(["node", str(ROOT / "tools/hub-browser.mjs")], check=True,
                           env={**os.environ, "HUB_UI_ORIGIN": origin, "HUB_UI_PASSWORD": PASSWORD,
                                "HUB_UI_FAILED_SOURCE": fixture_origin + "/b"})
        assert all(n["Evidence"]["ExitFamily"] == "IPv4" for n in dashboard()["Nodes"] if not n["Reason"])
        nodes_channel = request("/api/channels", "POST", {"Preset": "openclash"})
        assert request("/api/channels", "POST", {"Preset": "openclash"})["URL"] == nodes_channel["URL"]
        nodes_body, headers = request(nodes_channel["URL"], raw=True, anon=True)
        assert nodes_body.startswith(b"proxies:") and nodes_body.count(b"Same-name") == 2
        assert b"proxy-groups" not in nodes_body and b"rules:" not in nodes_body
        assert headers["Cache-Control"] == "private, no-store"
        request(nodes_channel["URL"], raw=True, anon=True, headers={"If-None-Match": headers["ETag"]}, expected=304)
        current = next(c for c in dashboard()["Channels"] if c["ID"] == nodes_channel["ID"])
        assert current["Receipt"] == "downloaded"
        receipt_path = "/api/channels/" + current["ID"] + "/receipt"
        request(receipt_path, "POST", {"Version": current["Version"], "Stage": "used"}, expected=400)
        for stage in ("imported", "used", "downloaded"):
            request(receipt_path, "POST", {"Version": current["Version"], "Stage": stage})
        request(receipt_path, "POST", {"Version": "older", "Stage": "imported"}, expected=400)
        for target in ("stash", "linux", "android", "windows", "openclash-full"):
            c = request("/api/channels", "POST", {"Preset": target})
            body, _ = request(c["URL"], raw=True, anon=True)
            assert b"proxy-groups:" in body and b"MATCH," in body and b"base-geosite-openai" in body
            if target == "stash":
                assert body.splitlines()[0] == ("#SUBSCRIBED "+c["URL"]).encode()
            else:
                assert not body.startswith(b"#SUBSCRIBED")
            if target == "linux":
                assert b"allow-lan: false" in body and b"bind-address: 127.0.0.1" in body
                p = work / "linux.yaml"
                p.write_bytes(body)
                subprocess.run([ENGINE, "-t", "-d", work, "-f", p], check=True, capture_output=True)
        # Editing one client template leaves the provider and other clients unchanged.
        linux=request("/api/channels","POST",{"Preset":"linux"})
        unaffected=request(nodes_channel["URL"],raw=True,anon=True)[0]
        base=request("/api/templates/linux")
        template={"Base":base["Base"],"Text":"mixed-port: 8791\nproxy-groups: [{name: Work, type: select, proxies: [PROXY]}]\nrules: [\"DOMAIN-SUFFIX,team.example,Work\"]"}
        preview=request("/api/templates/linux/preview","POST",template)
        assert preview["Nodes"]==2 and preview["Active"]>=1 and preview["RuleOrder"][0]=="DOMAIN-SUFFIX,team.example,Work" and preview["RuleOrder"][-1]=="MATCH,🐟 漏网之鱼" and "fixture-only" not in json.dumps(preview)
        assert b"8791" not in request(linux["URL"],raw=True,anon=True)[0]
        published=request("/api/templates/linux","PUT",template)
        changed=request(linux["URL"],raw=True,anon=True)[0]
        assert b"mixed-port: 8791" in changed and b"team.example,Work" in changed
        trial=work/"edited.yaml";trial.write_bytes(changed)
        subprocess.run([ENGINE,"-t","-d",work,"-f",trial],stdout=subprocess.DEVNULL,check=True)
        request("/api/templates/linux","PUT",template,expected=400)
        request("/api/templates/linux","PUT",{"Base":published["Base"],"Text":"proxy-providers: {external: {type: http}}"},expected=400)
        assert request(linux["URL"],raw=True,anon=True)[0]==changed
        assert request(nodes_channel["URL"],raw=True,anon=True)[0]==unaffected
        request("/api/templates/openclash",expected=400)
        assert request("/api/explain?host=team.example&id="+linux["ID"])["Layer"]=="设备模板"
        request("/api/templates/linux","PUT",{"Base":published["Base"],"Text":""})
        chain = request("/api/channels", "POST", {"Preset": "linux", "Name": "chain acceptance", "Strategy": "select",
                "Entry": next(n["ID"] for n in nodes if n["Source"]==a), "Exit": next(n["ID"] for n in nodes if n["Source"]==b)})
        request("/api/rules", "PUT", {"Rules": [
            {"Kind":"IP-CIDR","Value":"127.0.0.1/32","Policy":"CHAIN"},
        ]})
        config = request(chain["URL"], raw=True, anon=True)[0]
        assert b"dialer-proxy:" in config
        chain_port, controller = port(), port()
        chain_config = work / "chain.yaml"
        chain_config.write_bytes(f"external-controller: 127.0.0.1:{controller}\n".encode()+config.replace(b"mixed-port: 7890", f"mixed-port: {chain_port}".encode()).replace(b"log-level: warning", b"log-level: debug"))
        chain_log = work / "chain.log"
        with chain_log.open("wb") as f:
            chain_process = subprocess.Popen([ENGINE,"-d",work,"-f",chain_config], stdout=f, stderr=f)
        processes.append(chain_process)
        wait_tcp(chain_process,"127.0.0.1",chain_port)
        # A listening socket precedes first-time rule downloads. Verify that the
        # running engine actually loaded each provider before exercising routing.
        ctrl=urllib.request.build_opener(urllib.request.ProxyHandler({}))
        deadline=time.monotonic()+45
        while time.monotonic()<deadline:
            try:
                with ctrl.open(f"http://127.0.0.1:{controller}/providers/rules",timeout=2) as res: loaded=json.load(res)["providers"]
                if len(loaded)==62 and all(p["ruleCount"]>0 for p in loaded.values()): break
            except OSError: pass
            time.sleep(.15)
        else: raise AssertionError("Mihomo did not load the 62 reference rule providers")
        try:
            result = subprocess.check_output(["curl", "-fsS", "--max-time", "9", "--noproxy", "", "--socks5-hostname",
                  f"127.0.0.1:{chain_port}",fixture_origin + "/trace"])
        except subprocess.CalledProcessError as e:
            raise RuntimeError(chain_log.read_text()) from e
        assert result == b"loc=ZZ\nip=1.1.1.1\n"
        stop(chain_process)
        processes.remove(chain_process)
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
        assert resource.encode() not in request(stash["URL"], raw=True, anon=True)[0]
        request(f"/api/channels/{stash['ID']}/versions/{base}", "DELETE")
        request(f"/api/channels/{stash['ID']}/rollback", "POST", {"Version": base}, expected=400)
        agent_token = request("/api/agent-token", "POST")["Token"]
        request("/agent/v1/alerts", anon=True, expected=404)
        alerts = request("/agent/v1/alerts", anon=True, headers={"Authorization": "Bearer "+agent_token})["Alerts"]
        assert any(a["Kind"] == "sync" and a["Active"] for a in alerts)
        assert all(set(a) == {"Kind","Active","Count","Since","Changed"} for a in alerts)
        agent = request("/agent/v1/status", anon=True, headers={"Authorization": "Bearer " + agent_token})
        assert all("Issues" not in s for s in agent["Sources"])
        assert "Channels" not in agent and "fixture-only" not in json.dumps(agent)
        from datetime import datetime, timezone
        now = datetime.now(timezone.utc).isoformat()
        point = request("/api/probe-points", "POST", {"Name":"Second fixture", "Asset":nodes[0]["ID"]})
        receipt = {"At":now,"Region":"US","Reachable":True}
        request(point["URL"], "POST", receipt, anon=True, expected=404)
        point_headers = {"Authorization":"Bearer "+point["Token"]}
        request(point["URL"], "POST", receipt, anon=True, headers=point_headers)
        request(point["URL"], "POST", receipt, anon=True, headers=point_headers, expected=400)
        assert any(n["Points"] for n in dashboard()["Nodes"])
        request("/api/probe-points/"+point["ID"], "DELETE")

        vps = request("/api/sources", "POST", {"Name":"VPS fixture","Kind":"vps"}, expected=201)
        push = "/push/"+vps["ID"]
        payload = {"At":now,"Sequence":1,"Content":sub(ss_port_a,"fixture-only-a").decode()}
        vps_headers = {"Authorization":"Bearer "+vps["PushToken"]}
        request(push, "POST", payload, anon=True, expected=404)
        request(push, "POST", payload, anon=True, headers=vps_headers)
        request(push, "POST", payload, anon=True, headers=vps_headers, expected=400)
        request("/api/sources/"+vps["ID"], "DELETE")

        key = base64.b64encode(bytes(range(32))).decode()
        wg = request("/api/sources", "POST", {"Name":"WG fixture","Kind":"wireguard","Input":f"""
proxies:
  - {{name: tunnel, type: wireguard, server: wg.example.com, port: 51820, ip: 10.10.0.2, private-key: "{key}", public-key: "{key}", allowed-ips: ["10.10.0.0/24"], mtu: 1420}}
"""}, expected=201)
        request("/api/sources/"+wg["ID"]+"/sync", "POST")
        wireguard_asset = next(n for n in dashboard()["Nodes"] if n["Protocol"]=="wireguard")
        assert wireguard_asset["Reason"]
        path = "/api/nodes/"+wireguard_asset["ID"]+"/wireguard"
        request(path, anon=True, expected=401)
        wg_body, _ = request(path, raw=True)
        assert b"AllowedIPs = 10.10.0.0/24" in wg_body
        assert b"AllowedIPs = 0.0.0.0/0" not in wg_body
        assert b"tunnel" not in request(nodes_channel["URL"], raw=True, anon=True)[0]
        request("/api/sources/"+wg["ID"], "DELETE")
        if os.getenv("HUB_WG_LIVE") == "1":
            from wg_acceptance import verify
            verify(request, dashboard)
        # The pinned converter accepts the same strict Trojan TCP node via its
        # URI reader on Stash. Log neither the real URI nor a rendered secret.
        tcp=request("/api/sources","POST",{"Kind":"manual","Name":"Trojan TCP fixture","Input":"proxies:\n  - {name: tcp, type: trojan, server: proxy.example, port: 443, password: 'fixture@p:ss', sni: t.example, udp: true}\n"},expected=201)["ID"]
        request("/api/sources/"+tcp+"/sync","POST")
        assert not next(n for n in dashboard()["Nodes"] if n["Source"]==tcp)["StashReason"]
        request("/api/sources/"+tcp,"DELETE")
        # One source must survive both former limits and preserve a late entry.
        bulk_body="proxies:\n"+"".join(f"  - {{name: row-{i}, type: ss, server: bulk.example, port: {12000+i}, cipher: aes-128-gcm, password: fixture-only}}\n" for i in range(512))
        bulk=request("/api/sources","POST",{"Name":"bulk","Kind":"manual","Input":bulk_body},expected=201)["ID"]
        for _ in range(2):
            request("/api/sources/"+bulk+"/sync","POST")
            rows=[n for n in dashboard()["Nodes"] if n["Source"]==bulk]
            assert len(rows)==512 and any(n["Name"]=="row-511" for n in rows)
        request("/api/sources/"+bulk,"PATCH",{"Input":"proxies: []"})
        request("/api/sources/"+bulk+"/sync","POST",expected=422)
        assert len([n for n in dashboard()["Nodes"] if n["Source"]==bulk])==512
        request("/api/sources/"+bulk,"DELETE")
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
        print("PASS: login, two sources / same names, actual Shadowsocks fetch, failed sync, all outputs, two-hop Mihomo, rules, rollback, revocation, restart, isolated restore, authenticated VPS and observer reports, isolated WireGuard export")
    finally:
        for proc in reversed(processes):
            stop(proc)
        fixture.shutdown()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="magichub-acceptance-") as tmp:
        acceptance(pathlib.Path(tmp))
