# ADR 001：选择适合个人控制台的技术栈

状态：P0 采纳的 P1 实现方向。选择依据是维护和交付成本，不是框架跑分。尚未对真实节点吞吐、包大小或真机渲染性能给出测量结论。首次实现时记录依赖和运行时的确切版本并提交锁文件。

## 判断依据

产品主体是需登录的管理工作台、少量信息密集列表、筛选、可编辑规则顺序、证据抽屉。没有 SEO、服务端渲染或多人实时编辑需求。独立 NAS 部署应少依赖，前后端允许各自迭代，界面不能被一套后台主题锁住。同一判断下，并不存在对所有项目都“最佳”的框架。

| UI 路线 | 对本项目有利之处 | 放弃或采用的具体原因 |
| --- | --- | --- |
| Vue 3 + TS + Vite + Reka UI | 单文件组件能把模板、状态和局部样式放在一处；无样式交互原语适合构建符合本产品密度的弹层和选择器 | **采用。** 表格用原生语义，Dialog、Select、Popover 等优先用成熟原语。主题用 CSS 变量统一。首版不包装全套控件。 |
| React + Vite + Radix/shadcn | headless 与可复制源码的组件生态，复杂交互手段多 | 同样可行；此项目没有现成 React 团队或组件资产的前提。复制组件后升级和无障碍回归由维护者承担，当前优先较少自有组件代码。 |
| Svelte 5 + SvelteKit | 编译式组件、简洁的状态表达；适合小团队快速交付 | 工作台无服务端路由需求。引入另一套运行模型对规则回放和引擎适配帮助有限；若团队已有该专长可重开 ADR。 |
| Vue + Element Plus / 完整管理台模板 | 表格、表单、日期控件齐全，原型速度快 | 重度默认样式、桌面密度和弹层布局要持续覆写；我们要同时维护手机布局、品牌和证据阅读体验。可以按需引入专用组件，不全站套模板。 |
| 原生 HTML/CSS/JS | 零安装即可审阅，新仓库当天能看到体验 | **仅 P0。** 到规则编辑、状态复用、后台任务轮询阶段，纯 DOM 同步和焦点管理的维护成本过高。P1 迁移 token、SVG、交互和样例语义，不另造两套活的产品前端。 |

生产端使用 Vue Router 管理路由与可分享筛选；Vue 组件局部状态管理输入；远端列表和写后失效用 Vue Query。不默认同时引入 Pinia、第二个请求缓存或全局事件总线；引入新状态层需要一个现有工具不能解决的实际场景。样式以 CSS 自定义属性、Grid、Flex 和局部组件 CSS 为主，不把设计系统寄托在某一套 utility 类上。图标采用同一套线性 SVG，标志独立存放。

| 服务/存储路线 | 取舍 |
| --- | --- |
| Go 标准 HTTP + SQLite（WAL） | **采用模块化单体。** 单机控制台、后台有界并发、任务取消与单可执行文件交付契合；静态 Web 可以和 API 同源。SQLite 减少独立数据库维护。需要串行化短写事务，不能把持久库放在网络共享文件系统。 |
| Python + FastAPI | 服务和数据处理迭代快、契约生成成熟。首版探测要调用独立受控运行单元，优势不取决于 Python 算法生态；此处更重视网关/NAS 发版简单。 |
| TypeScript / Node 全栈 | 两端共享语言，但语言相同并不能取代运行时契约；后台任务、网关部署会多出 Node 服务运行时。保留 TS 用于 Web，接口由同一份契约生成类型。 |
| PostgreSQL + 队列系统 | 多写者、跨主机调度有优势；单用户规模尚不足以证明成本。等出现实际锁竞争、多个服务副本或独立 worker 需求再迁移，先保留明确的任务表边界。 |

选 SQLite 驱动时优先能覆盖 Linux amd64、arm64 的受维护方案，通过兼容性小样验证交叉构建、忙时重试和备份恢复，再锁定具体依赖。生产发行依赖固定版本，不用 latest；OmniSub 和实际引擎按版本及镜像摘要独立追踪。

## 推翻选择的条件

P1 用一张真实节点列表、一次异步任务、一张弹层和一个目标端真实产物验证选择。若 500 个节点分页仍卡、键盘操作破碎、Go 目标构建困难或 SQLite 写入长期争用，记录复现、评估更轻改动再更新本 ADR。不要为假设的万级规模做多服务拆分。

核对入口：[Vue 工具链](https://vuejs.org/guide/scaling-up/tooling.html)、[Reka UI](https://reka-ui.com/docs/overview/introduction)、[React 从零构建应用](https://react.dev/learn/build-a-react-app-from-scratch)、[shadcn/ui](https://ui.shadcn.com/docs)、[Svelte](https://svelte.dev/docs/svelte/overview)、[Element Plus](https://element-plus.org/en-US/)、[Vue Query](https://tanstack.com/query/latest/docs/framework/vue/overview)、[Go modules](https://go.dev/doc/modules/managing-dependencies)、[FastAPI](https://fastapi.tiangolo.com/)、[SQLite WAL](https://www.sqlite.org/wal.html)。
