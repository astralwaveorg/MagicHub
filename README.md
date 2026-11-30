<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/logo-dark.svg">
  <img src="brand/logo-light.svg" width="250" alt="MagicHub">
</picture>

# MagicHub · 个人代理控制中枢

MagicHub 管理自己的订阅、探测节点并向设备分发配置。家庭 OpenClash 可领取 Mihomo 纯节点地址，保留用户已有模板。Stash、Clash Verge Rev、FlClash 和 Mihomo 可领取完整配置。实际通过的环境和未验能力见[交付状态](docs/status.md)。

[用户指南](docs/user-guide.md) · [开发与验证](docs/development.md) · [部署、备份与回退](docs/deployment.md) · [设计文档](docs/README.md)

## 启动正式应用

需要 Go 1.25+、Node.js 22（至少 22.12）、Docker 和 Mihomo。本机使用私有 OmniSub；以下命令不会读取 P0 预览数据。

```sh
git clone git@github.com:astralwaveorg/MagicHub.git
cd MagicHub
docker run -d --name magichub-dev-omnisub --log-driver none \
  -p 127.0.0.1:42550:25500 -e SUBCONVERTER_LOG_LEVEL=error \
  ghcr.io/astralwaveorg/omnisub:v1.12.1@sha256:42edf5d85c3bf25e6812cdbfe836a742810e5277db5ad9d09c3dde4ca5a71c71
(cd apps/web && npm ci && npm run build)
mkdir -p .local
(cd services/hub && go build -trimpath -ldflags="-X main.buildRevision=$(git rev-parse HEAD)" -o ../../.local/hub .)
export HUB_WEB="$PWD/apps/web/dist" HUB_DATA="$PWD/.local/data"
.local/hub bootstrap
.local/hub
```

打开 `http://127.0.0.1:4180`。一次性设置码有效 15 分钟；填入设置码和密码管理器生成的管理员密码。密码保存在本人的密码管理器中。第一次使用：添加来源并等待同步，运行探测，选择配置并复制地址。回环地址只能在同一台机器下载。向其他设备交付需使用受信任的 HTTPS 域名。

P0 样板保留在 [preview](preview/)；有需要时可用 `python3 tools/preview.py serve` 单独查看。
