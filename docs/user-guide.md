# 第一次使用 MagicHub

1. 登录后，在「来源与节点」点「添加来源」。在弹窗里填写名称，粘贴私人 HTTPS 订阅地址。添加后 MagicHub 会尝试同步。如果失败，到「我的来源」查看原因。不要把私人订阅地址发给公共转换器。
2. 在「节点测试」点「测试节点」。展开节点可看出口地区、结果有效期、未入组原因及 Stash 兼容情况。同步失败会保留上次导入的节点。测试过期或连接参数变化后，旧测试结果会失效。
3. 打开「配置」，选设备或应用。用自己的 OpenClash 模板时点「复制纯节点地址」，其他应用点「复制配置地址」。浏览器无法自动复制时，从弹窗手动复制。下载之后还需在设备上导入并测试。

| 设备 | 从哪里使用地址 | 验收 |
| --- | --- | --- |
| OpenWrt / OpenClash | 在「家庭路由器 · OpenClash」点「复制纯节点地址」。把地址填进自己模板的 HTTP `proxy-providers` 条目。 | 手动更新该 provider。核对节点数量和原有 DNS 与规则，再访问一个应走代理的站点。 |
| iOS / macOS Stash | 从 URL 下载完整配置，选中后启动代理。若需暂停家庭 Wi-Fi，在 Stash 本机 On Demand 的 SSID 条件中配置，并切换 Wi-Fi/蜂窝检查；不同系统版本入口可能不同。 | 分别记录下载、启用、切网和业务访问。 |
| Windows / Clash Verge Rev | 在订阅页新增远程配置并启用；按需在本机打开系统代理或 TUN。 | 确认应用与 Mihomo 版本，以及工况是否开启 TUN。 |
| Android / FlClash | 新增远程配置并选择它；按 Android 提示授权 VPN。 | 确认 VPN 已启用、休眠后可更新。 |
| Linux / Mihomo | 下载 YAML 到本地安全目录，执行 `mihomo -t -f config.yaml`，再执行 `mihomo -f config.yaml`。 | 确认只监听 `127.0.0.1:7890`。可用 `curl --proxy http://127.0.0.1:7890 https://example.com` 测试一条请求。 |

OpenClash 自有模板可参考以下结构，保留模板已有组、规则与 DNS。下载地址保存在你的路由器上，不要贴到工单或聊天中。

```yaml
proxy-providers:
  MagicHub:
    type: http
    url: "<粘贴 MagicHub 纯节点地址>"
    path: ./proxy_provider/magichub.yaml
    interval: 3600
proxy-groups:
  - name: MyProxy
    type: select
    use: [MagicHub]
```

如果想只撤销某台设备的地址，在「配置 → 新建独立地址」为它创建一个地址。撤销后，设备无法再用这个地址下载。已导入的配置和已建立的连接需要在设备上处理，机场凭据需要在订阅来源处处理。暂停 MagicHub 前，可保留未撤销的本地配置。家庭网关还应保留局域网管理入口和原模板。

要测试 Wikipedia，在「分流规则 → 代理组」勾选「测试 Wikipedia 首页」，保存后重新测试指定节点。你也需要在设备上只用该节点打开 Wikipedia，再点「确认设备测试通过」。只有首页测试和设备结果都有效时，节点才会进入 VERIFIED。这个结果不能证明其他网站、账号或地区也能使用。同出口的测试结果仅供参考。

在另一条网络测试时，打开「运行记录 → 工具与密钥 → 从另一台设备测试」，生成指定节点的测试凭据。选好本机代理后，运行 `python3 tools/point-report.py <回执入口>`。脚本只提交结果，不发送订阅。

导入 WireGuard 时，选「WireGuard 隧道」来源。在节点详情可下载隧道配置。配置需要明确的 `allowed-ips`，不会添加 IPv4 或 IPv6 默认路由。下载后还需在设备上确认隧道能建立连接。
