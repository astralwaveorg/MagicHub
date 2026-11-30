# 第一次使用 MagicHub

1. 在 MagicHub 登录，打开「来源与节点」，添加私人 HTTPS 订阅。保存后会尝试同步；出现 502、空响应或不能转换时，查看来源状态，不要把私人链接发给公共转换器。
2. 在「节点证据」点击测试。实际收到探测端点响应的节点才可进入基础组。展开任一节点可查有效期、出口地区、Stash 排除原因。来源失败不会清空上次快照；过期或连接参数变更会使旧证据失效。
3. 回到「配置中心」选设备、点「复制地址」。遇到剪贴板权限限制就从弹窗手动复制。要长期使用，再按设备验证。

| 设备 | 从哪里使用地址 | 验收 |
| --- | --- | --- |
| OpenWrt / OpenClash | 用「家庭路由器 · OpenClash」复制 **Mihomo 纯节点** URL，填进自己模板的 HTTP `proxy-providers` 条目。 | 手动更新该 provider，确认节点数量、模板原有 DNS 与规则，并试一个应代理的站点。 |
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

要独立撤销某台设备，先从「签发独立地址和个性配置」领取具名地址，再把它交给该设备。撤销会阻止后续下载；已经导入的文件、已经建立的连接、机场凭据要分别在设备和上游处理。需要暂停 Hub 时，可保留尚未撤销的本地文件作为回退。家庭网关另外保留局域网管理入口和原模板。

如需测试服务资格，在「分组与规则」同意访问 Wikipedia 公共首页并重新测指定节点。能打开首页只记服务可达。用指定设备和指定节点验证后，才能记录设备回执；两项都有效时才进入 VERIFIED。其他服务、账号或地区应用结果不能从这项推断。相同出口的参考证据不当作本节点实测。另一条网络用「运行记录 → 补充观测点」领取单节点回执凭据，选定本机代理后运行 `python3 tools/point-report.py <回执入口>`；只提交结果，不向观测点发送订阅。

WireGuard 用「WireGuard 专用接入」来源导入。可在节点详情下载专用隧道配置，需要明确的 `allowed-ips`，不会添加 IPv4 或 IPv6 默认路由。没有建立实际隧道时，不能把导出当作握手成功。
