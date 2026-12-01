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

首次登录：通过 SSH 终端在部署主机执行 `docker compose -p magichub -f ops/compose.yml exec hub /usr/local/bin/hub bootstrap`。在浏览器输入一次性设置码，再设一个至少 6 位且含字母和数字的密码。设置码 15 分钟内有效，只能使用一次。不要复制到聊天、自动部署日志或代码仓库。

## 备份与恢复

```sh
docker compose -p magichub -f ops/compose.yml exec hub /usr/local/bin/hub backup /backup/hub-01.sqlite
```

SQLite 在线备份使用 `VACUUM INTO`，不能用裸拷正在运行的 SQLite 文件取代。备份数据库和 `/data/key` 配对保管在受限、加密的位置，勿上传 Git 或聊天。定期在独立卷演练：把配对 key 放进空数据目录，权限仅运行账号可读，从同一版本运行 `hub restore /backup/hub-01.sqlite`，再在独立入口确认登录、规则与设置可用。恢复会隔离旧来源、节点、发布和上游资源，轮换签名世代并使旧分发、VPS 和 Agent 凭据失效。审查后重新填写来源和规则资源、重新探测和签发。这样旧快照不会越过备份后发生的撤销。不要在原卷上执行 restore。

恢复旧配置：打开「配置 → 版本记录」，选择仍可用的版本。恢复旧版会暂停该地址自动更新。核对后点「恢复自动更新」。已撤销、过期或缺失连接凭据的版本不能下载。

程序回退：使用上一个兼容镜像，核对数据库版本，保持同一份实时数据。新设置的管理员密码使用 Argon2id，程序回退也必须选支持该格式的镜像。已有 bcrypt 密码继续可用，登录不会改写旧哈希。若要撤掉首次域名切换，还原先前保存的 upstream。验证代理配置后重载，再访问确认。

排障：在「来源与节点」查看同步失败或未入组原因。在「分流规则 → 匹配查询」核对匹配结果。「运行记录」可按时间找失败事件。需要检查公网入口时，在 GitHub Actions 手动运行 Hub，填入生产提交的完整 SHA。不要提交私人订阅或下载凭据。

## 公网 IPv6 的专用入口

正式域名的标准端口使用专用 TLS 监听。只把进入 WAN、发往当前公网 IPv6 的 TCP 443 转到此监听；保留原有 8443。专用监听只接受站点域名的 SNI 与 HTTP Host，其他 TLS 域名拒绝握手，域名不匹配的 HTTP 请求返回 421。Hub 仍只监听 NAS 回环地址。

若外网无法打开，先从内网核对专用监听的证书和版本，再用同一组外部 IPv6 节点分别访问 443 和 8443 的公开 `/healthz`。同时观察 WAN 上发往本机这两个端口的建连请求及转发计数；不记录订阅路径或请求内容。仅通过 8443 不代表标准地址可用。若 8443 成功，而 443 超时且未到 WAN，应先核实上游入站策略。

撤回入口时先撤销本次 WAN 转发和对应防护规则，再删除专用 TLS 监听并校验、重载代理。保留原站点、8443 和应用数据。配置变更时在网关与 NAS 分别保存了只针对本次改动的回退脚本；脚本发现配置已变动会停止，避免覆盖后续修改。

「运行记录 → 故障与恢复」把同类故障合并为一条：来源同步失败、探测器异常、配置没有可用节点。恢复后保留 24 小时，历史变化可在操作记录查阅。外部监控可使用已有只读 Agent 密钥轮询 `GET /agent/v1/alerts`，在请求头传 `Authorization: Bearer <密钥>`。响应只含类别、状态、数量和时间；站点不向外部发送通知。需要让监控发通知时，由管理员在自己的监控工具选择目的地。

忘记管理员密码时，在 NAS 的 Bash 终端运行下面的命令。输入不回显。它只重设现有管理员；重启 Hub 后旧登录会话失效，设备订阅地址继续有效。

```bash
(read -rsp '新密码：' mh_recovery && echo >&2 && printf '%s\n' "$mh_recovery" | docker exec -i magichub-hub-1 hub reset-password) && docker restart magichub-hub-1
```
