"""Two isolated Linux peers for the optional end-to-end tunnel acceptance."""
import contextlib
import json
import subprocess
import uuid


def verify(request, dashboard):
    net = "magichub-wg-" + uuid.uuid4().hex[:12]
    image = "magichub-wg-acceptance"

    def docker(*args, data=None):
        return subprocess.run(["docker", *args], input=data, stdout=subprocess.PIPE,
                              stderr=subprocess.DEVNULL, check=True).stdout

    def shell(container, command, data=None):
        return docker("exec", "-i", container, "bash", "-euo", "pipefail", "-c", command, data=data)

    with contextlib.ExitStack() as clean:
        docker("network", "create", "--internal", net)
        clean.callback(docker, "network", "rm", net)
        peers = []
        for role in ("server", "client"):
            cid = docker("run", "-d", "--network", net, "--network-alias", role+".wg.test",
                         "--read-only", "--tmpfs", "/tmp", "--log-driver", "none",
                         "--cap-drop", "ALL", "--cap-add", "NET_ADMIN", "--cap-add", "NET_RAW",
                         "--security-opt", "no-new-privileges", image).decode().strip()
            clean.callback(docker, "rm", "-f", cid)
            peers.append(cid)
        server, client = peers
        client_key = shell(client, "wg genkey")
        client_pub = shell(client, "wg pubkey", client_key)
        server_pub = shell(server, "umask 077; wg genkey >/tmp/key; wg pubkey </tmp/key")
        shell(server, "ip link add wg0 type wireguard; ip addr add 10.10.0.1/24 dev wg0; "
              "wg set wg0 private-key /tmp/key listen-port 51820; "
              "read -r pub; wg set wg0 peer \"$pub\" allowed-ips 10.10.0.2/32; ip link set wg0 up",
              client_pub)
        spec = {"name": "isolated tunnel", "type": "wireguard", "server": "server.wg.test",
                "port": 51820, "ip": "10.10.0.2", "private-key": client_key.decode().strip(),
                "public-key": server_pub.decode().strip(), "allowed-ips": ["10.10.0.1/32"]}
        source = request("/api/sources", "POST", {"Name":"Isolated WG peers", "Kind":"wireguard",
                         "Input":json.dumps({"proxies":[spec]})}, expected=201)["ID"]
        clean.callback(request, "/api/sources/"+source, "DELETE")
        request("/api/sources/"+source+"/sync","POST")
        a = next(n for n in dashboard()["Nodes"] if n["Source"] == source)
        body, _ = request("/api/nodes/"+a["ID"]+"/wireguard", raw=True)
        shell(client, "umask 077; cat >/tmp/wg0.conf; wg-quick up /tmp/wg0.conf", body)
        shell(client, "ping -nq -I wg0 -c 2 -W 3 10.10.0.1 >/dev/null; "
              "wg show wg0 latest-handshakes | awk '$2>0 {seen=1} END{exit !seen}'")
        print("PASS: Hub WireGuard export, native wg-quick import, authenticated handshake and private tunnel traffic")
