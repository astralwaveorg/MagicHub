<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/logo-dark.svg">
  <img src="brand/logo-light.svg" width="275" alt="MagicHub">
</picture>

# MagicHub · 个人代理控制中枢

MagicHub 要解决的是一个具体问题：你有多个机场、一些自建节点和几种设备，怎样用一条订阅拿到合适的节点和规则，并且知道**为什么某个节点被选中**？

这一版是从零初始化的 **P0：产品规格、原创品牌和可操作的界面样板**。你可以选择五种设备预设、复制示例地址、查看节点证据、检查分组与规则。示例不会联网探测，复制出的地址不能用于代理。真实来源接入、节点测试和配置分发从 P1 开始，进度见[实施路线](docs/roadmap.md)。

[文档导航](docs/README.md) · [按使用场景体验](docs/user-guide.md) · [本地开发](docs/development.md) · [测试部署](docs/deployment.md) · [协作约定](AGENT.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/desktop-dark.png">
  <img src="docs/images/desktop-light.png" alt="MagicHub 桌面配置中心：家庭路由器、Apple 和 Windows 三种常用配置及节点证据">
</picture>

[浅色桌面](docs/images/desktop-light.png) · [深色桌面](docs/images/desktop-dark.png) · [移动端布局](docs/images/mobile-dark.png)

## 本地运行

只需要 **Python 3.9 或更新版本**，不需要注册账号、安装前端依赖或启动数据库。

```sh
git clone git@github.com:astralwaveorg/MagicHub.git
cd MagicHub
python3 tools/preview.py serve
```

打开 **http://127.0.0.1:4173/preview/**。使用 Ctrl+C 停止；修改后重启即可载入新资源。如果没有 GitHub SSH 权限，也可以通过 HTTPS 克隆。检查文档与资源用 `python3 tools/check.py`（另需 Node.js 20+）；输出静态测试包用 `python3 tools/preview.py build`，产物在 `dist/site/`。

**三件值得试的事：**

1. 配置中心选“路由器”：OpenWrt 是平台，OpenClash 是工具，这个预设只输出 Mihomo 节点，给使用自己模板的人。
2. 节点资产搜“东京”：详情显示业务证据来自同出口复用；它与本节点实测不同。换一个协议筛选，观察空结果和恢复路径。
3. 分组策略依次看“节点分组、业务策略、分流规则”：第一项决定谁能入组，第二项决定怎么选，第三项决定什么流量交给它。

## 产品边界

| 对象 | 设计决定 |
| --- | --- |
| 节点与证据 | 机场、自建、专用隧道分别管理。身份不依赖名字；出口地区、连接可用和具体服务资格分别记证据。 |
| OmniSub | 自有、可独立演进的节点转换器。它解释哪些字段能保留；Hub 管理资产、检测、规则与发布。 |
| 分流与交付 | 一份业务意图分别适配 Mihomo 和 Stash。默认预设一键领取，路由器支持仅节点，个性配置与独立设备凭证按需使用。 |
| 运行与恢复 | 发布包固定依赖；失效节点不污染其他业务。保留可用旧版本，但不让回滚重新发放已撤销凭据。 |

规划支持家庭 OpenWrt/OpenClash、Apple/Stash、Windows/Clash Verge Rev、Android/FlClash、外部 Linux/Mihomo；“计划支持”不代表已经完成真机验证。

## 技术与仓库

正式工作台选 **Vue 3 + TypeScript + Vite + Reka UI**，服务端选 **Go + SQLite**，通过私有协议接入 OmniSub。为何暂不采用 React、SvelteKit、整套后台模板或独立队列，见[技术比较与取舍](docs/decisions/001-stack.md)。当前无依赖的静态样板用于确认交互，不是另外一套正式前端。

| 现在已有 | 用途 |
| --- | --- |
| [brand/](brand/) | SVG 标志、明暗字标、favicon 和 Apple 主屏图标 |
| [preview/](preview/) | 浏览器可操作的设计样板，所有数据都是示例 |
| [docs/](docs/) | 产品、规则、接口、UI、技术决策、使用、开发、测试、部署与运维 |
| [tools/](tools/) · [ops/](ops/) | 本地服务、打包、轻量检查、可选浏览器回归和测试容器 |
| [CI](.github/workflows/preview.yml) | 验证并保存带提交号的预览包，不自动部署生产 |

P1 才会创建 `apps/web/` 与 `services/hub/`。下一位开发者可直接从 [AGENT.md](AGENT.md) 接手；实际通过的检查和未验边界见[验证记录](docs/verification.md)。
