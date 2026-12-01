# 完整配置的基础模板

来源：[Aethersailor / Custom_OpenClash_Rules](https://github.com/Aethersailor/Custom_OpenClash_Rules)。原作者基于 ACL4SSR 编写，用户提供的 INI 原文保存在同目录。MagicHub 从中读取 63 个策略组和 63 条有序规则（含最终匹配）。

OpenClash 的「仅节点」继续使用路由器上的模板。另选「完整配置」，即可使用这里的分流。Stash、Clash Verge Rev、FlClash 和 Linux/Mihomo 使用同一套基础规则。Hub 按目标选择能保留认证和传输参数的节点；Stash 使用自己的订阅更新头，Mihomo 使用回环监听。平台的 VPN 权限、网关接管和 DNS 劫持需由客户端配置。

- 先匹配管理域名保护、个人规则、外部规则和设备自定义规则，再按 INI 顺序匹配基础规则。可在「模板与规则」里按域名或 IP 查询。结果按默认选择预估；实际路径还取决于设备选择、端口、DNS 和当时的可达性。
- 地区按 Hub 实测的出口归类。家宽、低倍率按来源名称归类，不代表已核实线路属性。空地区不参与故障切换；必须代理的业务没有合格候选时拒绝。Zoom、Bahamut 等保留原文明确允许的直连选项。ChatGPT 的地区顺序不代表该节点具有账号或服务资格。
- 客户端从同一 MagicHub 下载 62 个固定版本的公共规则集。访问这些文件不需要私人地址。域名、网段和端口规则转换为两种引擎可用的 classical YAML；量词中含逗号的正则改写为等价表达式，IPv6 网段显式标为 IP-CIDR6。订阅和个人规则仍须有效的下载凭据。
- 资源来源、SHA-256 和条数在 `services/hub/fullbase/manifest.json`。仓库已包含压缩数据，普通构建不联网取规则。维护者升级规则时，先审阅 `tools/build-full-base.py` 中的固定提交，再运行 `python3 tools/build-full-base.py`。保留旧摘要的 .gz，供旧版本直到回退或更新时继续下载。

Aethersailor 的模板和规则改编部分按 [CC BY-SA 4.0](licenses/Custom_OpenClash_Rules.txt) 分发。分类数据来自 [MetaCubeX / meta-rules-dat](https://github.com/MetaCubeX/meta-rules-dat)，项目的 [GPL-3.0 许可](licenses/meta-rules-dat.txt) 随附；数据构建使用的上游来源及说明见该项目。生成脚本和清单保留转换过程与来源。
