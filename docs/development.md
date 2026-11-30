# 开发与验收

从 [README](../README.md) 启动真实应用。改动订阅、认证、撤销和规则时运行以下检查：

```sh
(cd services/hub && go test ./... && go vet ./...)
(cd apps/web && npm ci && npm run build)
python3 tools/check.py
HUB_BROWSER=1 python3 tools/hub-acceptance.py
```

验收脚本使用 README 的 OmniSub 和刚构建的 `.local/hub`。它会为 Hub、来源和两个 Mihomo Shadowsocks 监听器创建独立回环端口、凭据和临时目录。可省略 `HUB_BROWSER=1` 跳过 Chrome；Chrome 也可通过 `CHROME_PATH` 指定。别将 `HUB_TEST_LOOPBACK` 用在生产。服务启动时会拒绝在公网监听的测试模式。

同一 Git SHA 构建和验收 Linux 容器：

```sh
REV=$(git rev-parse HEAD)
export HUB_IMAGE=magichub:$REV
docker build -f ops/hub.Dockerfile --build-arg REVISION="$REV" -t "$HUB_IMAGE" .
docker compose -p magichub-acceptance -f ops/acceptance.yml run --build --rm test
docker compose -p magichub-acceptance -f ops/acceptance.yml down
```

- `apps/web/` 为 Vue 3 和 Reka UI 工作台。只有通过登录后才拉取私有数据。
- `services/hub/` 为 Go 服务：`nodes.go` 校验输入和 OmniSub 结果；`work.go` 同步和探测；`delivery.go` 编译配置、解释规则与核验版本；`operations.go` 负责运维；`store.go` 维护 SQLite 模式版本和加密持久化。当前迁移号为 1。
- `ops/` 包含正式和测试容器配置。验收用镜像在同一候选之上加 Python 测试工具，生产镜像不包含这些工具。

生产依赖 OmniSub 自有实例的 `/sub` 并使用固定镜像摘要；Hub 只交给它已校验的节点内容，在独立无公网的容器网络中完成转换。继续扩展协议时，先更新输入字段白名单，再用真实转换输出核验连接字段。需要平台特化的字段须给出适配与反例，不能在比较前删掉无法理解的字段。默认不接纳关闭 TLS 验证的节点。设计取舍见 [ADR 002](decisions/002-first-service.md)。

验证原生 WireGuard 导出时，可单独运行双端握手验收。需要支持 WireGuard 的 Linux Docker 内核。两端在一次性内部网络中运行，仅有各自网络空间的权限，不使用宿主机网络、生产来源或现有隧道。

```sh
docker build -f ops/wireguard-test.Dockerfile -t magichub-wg-acceptance .
HUB_WG_LIVE=1 python3 tools/hub-acceptance.py
```

脚本生成临时密钥、从 Hub 下载配置，用 `wg-quick` 原样导入，同时检查非零握手时间和经隧道到达对端的实际流量。结束时删除两个容器和内部网络。
