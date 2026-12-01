<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/logo-dark.svg">
  <img src="brand/logo-light.svg" width="250" alt="MagicHub">
</picture>

# MagicHub · 个人代理控制中枢

MagicHub 管理自己的订阅、探测节点并向设备分发配置。OpenClash 默认只领节点，沿用路由器上的模板。也可以和 Stash、Clash Verge Rev、FlClash、Linux/Mihomo 一样，直接领用基于 [Full Fallback](docs/template/README.md) 的完整配置。实际通过的环境和未验能力见[交付状态](docs/status.md)。

[用户指南](docs/user-guide.md) · [开发与验证](docs/development.md) · [部署、备份与回退](docs/deployment.md) · [设计文档](docs/README.md)

## 启动正式应用

需要 Go 1.25+、Node.js 22（至少 22.12）、Docker 和 Mihomo。本机使用私有 OmniSub；以下命令不会读取 P0 预览数据。

```sh
git clone git@github.com:bevelic/MagicHub.git
cd MagicHub
docker run -d --name magichub-dev-omnisub --log-driver none \
  -p 127.0.0.1:42550:25500 -e SUBCONVERTER_LOG_LEVEL=error \
  ghcr.io/bevelic/omnisub:v1.12.1@sha256:42edf5d85c3bf25e6812cdbfe836a742810e5277db5ad9d09c3dde4ca5a71c71
(cd apps/web && npm ci && npm run build)
mkdir -p .local
(cd services/hub && go build -trimpath -ldflags="-X main.buildRevision=$(git rev-parse HEAD)" -o ../../.local/hub .)
export HUB_WEB="$PWD/apps/web/dist" HUB_DATA="$PWD/.local/data"
.local/hub bootstrap
.local/hub
```

打开 `http://127.0.0.1:4180`。在 15 分钟内填入一次性设置码，并设置管理员密码。新密码至少 6 位，同时包含字母和数字。请把密码保存在密码管理器中。第一次使用时，先添加来源并同步，再测试节点，最后从「配置」复制地址。回环地址只能在同一台机器下载。其他设备需使用受信任的 HTTPS 域名。

P0 样板保留在 [preview](preview/)；有需要时可用 `python3 tools/preview.py serve` 单独查看。
