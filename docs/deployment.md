# 部署、备份与回退

发布前，用同一提交通过 [隔离验收](development.md)。远端 `main` 的 Hub CI 通过后会提供验证过的 Linux x86_64 镜像；核对 `SHA256SUMS` 后以 `docker load` 加载，避免在 NAS 重复下载构建依赖。`/healthz` 返回构建注入的提交号，只表示应用与数据库可以读取。还要检查首次登录、来源同步、下载和撤销。核对远端 `main`、镜像的 `org.opencontainers.image.revision` 标签和公网 `/healthz`。

## 部署

```sh
export HUB_IMAGE=magichub:<完整提交 SHA>
export HUB_PUBLIC=https://magichub.top
export HUB_PORT=4180
docker compose -p magichub -f ops/compose.yml up -d
curl -fsS "http://127.0.0.1:$HUB_PORT/healthz"
```

生产使用独立 Compose 项目、SQLite 卷和 OmniSub 容器。Hub 只暴露宿主机回环，外部 HTTPS 由反向代理处理。加入 [位置配置](../ops/magichub.location.conf) 前保留 TLS、ACME 和原 upstream 的可回退副本，先执行 `nginx -t`。替换后仅重载代理；保留旧服务和数据用于恢复。不要记录带令牌的下载路径和请求头；错误日志和 WAF 也要排除这些路径。 `HUB_PUBLIC` 必须与浏览器地址完全一致。开启 TLS 和无共享缓存，再允许用户登录。生产不能启用 `HUB_TEST_LOOPBACK`。

首次登录：通过 SSH 终端在部署主机执行 `docker compose -p magichub -f ops/compose.yml exec hub /usr/local/bin/hub bootstrap`。在可信终端读取一次性设置码，在浏览器设置密码。码 15 分钟失效，仅可使用一次；不要复制到聊天、自动部署日志或代码仓库。

## 备份与恢复

```sh
docker compose -p magichub -f ops/compose.yml exec hub /usr/local/bin/hub backup /backup/hub-01.sqlite
```

SQLite 在线备份使用 `VACUUM INTO`，不能用裸拷正在运行的 SQLite 文件取代。备份数据库和 `/data/key` 配对保管在受限、加密的位置，勿上传 Git 或聊天。定期在独立卷演练：把配对 key 放进空数据目录，权限仅运行账号可读，从同一版本运行 `hub restore /backup/hub-01.sqlite`，再在独立入口确认登录、规则与设置可用。恢复会隔离旧来源、节点、发布和上游资源，轮换签名世代并使旧分发、VPS 和 Agent 凭据失效。审查后重新填写来源和规则资源、重新探测和签发。这样旧快照不会越过备份后发生的撤销。不要在原卷上执行 restore。

配置回退：在「配置中心 → 版本」选仍可用版本，回退后会冻结自动发布；核对后点「恢复自动发布」。已撤销、过期或缺失连接凭据的版本不能下载。程序回退：使用上一个兼容镜像；确认迁移号匹配并保持同一份实时数据。若要撤掉首次域名切换，还原预先保存的 upstream 并验证代理配置、重载和再次访问。

排障：先看「来源与节点」里的拒绝原因，再到「分组与规则」解释首命中，最后按时间在「运行记录」找失败事件与发布版本。生产只读外网验证可通过 GitHub Actions 的 Hub 手动运行，传入运行提交的完整 SHA。它不接受私人订阅和下载凭据。
