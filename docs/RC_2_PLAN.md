# 0.1.0-rc.2 开发方案

2026-12-16 · **方案已确认，待实施** · [验收台账](RC_2_PROGRESS.md) · [开发规范](DEVELOPMENT.md) · [原发行验收记录](https://github.com/Leovikii/sing-man/blob/c3060593c44375447e500c0d32150a22e8abb76f/docs/V0_1_0_PROGRESS.md)

维护者已手动删除原正式版 GitHub Release 和标签 `v0.1.0`。沿用当前 `dev` 代码（起点 `c306059`），保留 RC 1 之后的全部修复。原 0.1.1 草案并入本方案。下一次交付为预发行 `0.1.0-rc.2`，验收后再决定是否需要 RC 3。

## 范围与边界

- Windows、Debian、OpenWrt 共用配置原文、索引字段、校验和操作规则。宿主负责路径、权限、服务控制和界面可用能力。共享契约、适配器、预览夹具和测试同步更新。
- 全新安装直接采用新结构。无旧格式读取、迁移、双写或降级转换。已有安装先自行备份原文和订阅信息，再使用干净数据目录。安装或启动不得静默清空或覆盖已有数据。配置操作失败时的事务恢复继续保留。
- 先确定 D1 数据结构与 D2 共享契约，再将配置操作和订阅处理接入共享后端，最后完成共享界面、宿主验收与预发行。发布前同步更新界面规范、使用说明和变更日志。

## RC2-D1 配置原文与应用数据

三端在各自的数据根目录下统一使用 `settings.json` 和 `profiles/`。用户只需备份 `profiles/` 即可保留配置及其订阅信息，另存 `settings.json` 可保留应用偏好。宿主状态、认证信息和内核缓存不随配置档案复制。

| 用途 | Windows | Debian | OpenWrt |
| --- | --- | --- | --- |
| Sing Man 用户或管理数据 | `%LOCALAPPDATA%\Sing Man` | `/etc/sing-man` | `/etc/sing-man` |
| 生效配置 | 服务在 `%ProgramData%\Sing Man\run` 生成临时文件 | 默认 `/etc/sing-box/config.json` | 默认 `/etc/sing-box/config.json` |
| 内核工作目录 | 服务目录 `run\<SID>` | 默认 `/var/lib/sing-box` | 默认 `/usr/share/sing-box` |
| 维护与回退 | 沿用现有应用和服务暂存目录 | `/var/lib/sing-man` | `/usr/lib/sing-man/state` |

### 共享数据结构

以下路径相对于各平台的用户或管理数据根目录。

| 路径 | 内容与写入规则 |
| --- | --- |
| `settings.json` | `appearance` 保存主题、配色和语言，`updates` 保存应用及内核预览开关和下载加速偏好，`overrides.enabled` 保存覆盖总开关。平台专属选项仅写入本机对应的 `windows` 或 `linux` 分组，沿用现有默认值。 |
| `profiles/index.json` | `activeProfileId` 指向当前档案或留空。`profiles` 列表记录 `id`、`name`、`source`、订阅地址、上次成功更新时间和每份档案的覆盖选项。按来源省略不适用字段。 |
| `profiles/<UUID>.json` | 一份完整的 sing-box 配置，内容见 [N1](#rc2-n1-三种配置来源)。重命名不换 ID。格式化、覆盖和面板参数注入只作用于显示或生效副本。 |

[D2 共享后端](#rc2-d2-共享后端重构)负责读写以上结构。更新单个设置时保留其他分组，避免 GUI、WebUI、CLI 和 TUI 交替写入造成数据丢失。

### 宿主与内核目录

| 平台 | RC 2 目标布局 |
| --- | --- |
| Windows | 外观偏好并入 `settings.json`，自动连接与关闭行为归 `windows`。窗口位置、面板端口及系统代理恢复记录分别归 `runtime/window.json`、`runtime/dashboard-port`、`runtime/proxy.json`。代理恢复前不得清除恢复记录。保留独立的 `webview/` 和受保护的 `%ProgramData%\Sing Man\core`、`run`。 |
| Debian、OpenWrt | 界面偏好并入 `settings.json`，WebUI 启用开关、启动延迟等归 `linux`。监听与认证数据独立保留在 `host.json`，维持服务权限边界。运行套接字和临时进度留在 `/var/run/sing-man`。 |
| Linux 维护与回退 | 将原 `manager.json` 的应用选项、档案索引、设备内部状态按职责拆分。生效配置摘要、安装校验状态、接管前备份 `core-origin.json` 和事务记录归上表的持久状态目录。保留发行验签公钥及更新源设置，不新增订阅证书目录。 |

新布局不再单独生成 `appearance.json`、`preferences.json`、`cli-mode.json` 或根目录的 `manager.json`。上述归属仅定义新安装的写入位置，不迁移旧文件。实施时同步调整[安装脚本](../shell/installer/main.sh)及生成的发布脚本，核对 WebUI 启用状态读取、卸载前的接管检查和恢复顺序。内核运维继续由 Go 后端负责。

Linux 内核路径以 systemd 或 UCI 的实际设置为准。sing-box 管理自身缓存、规则集和面板资源，网页偏好由 WebView2 或浏览器保存。

### 备份与一致性

- 备份时一并保留索引及其引用的 JSON 文件。仅按索引和合法 UUID 定位档案，禁止用显示名称拼接路径或把 `index.json` 当作配置加载。跨平台使用节点订阅时，按目标平台模板重新合成并校验后再启用。普通同平台重启和升级遵循 [N4](#rc2-n4-合成与更新)。

- 原文和索引可能含凭据。Windows 沿用用户目录权限，Linux 原文目录 `0700`、文件 `0600`。复用安全读写，防止路径越界和链接替换。日志、错误提示及验收材料不记录完整订阅地址、密钥或节点凭据。
- 复用临时写入与事务恢复，保证原文、索引和生效配置一致。覆盖前检查外部改动，遇到冲突提示重新加载。单份文件缺失或损坏时仍可管理其条目和其余配置。

## RC2-D2 共享后端重构

**P0，待实施。** Windows 的 [configure](../cmd/gui/backend_windows.go) 和 [applyState](../cmd/gui/core_windows.go) 与 Linux 的 [manageProfile](../internal/manager/profiles.go) 和 [applyConfiguration](../internal/manager/configuration.go) 分别决定何时下载、校验和切换。RC 2 将这些共同决策收束到同一份 Go 实现，消除非活动配置保存前校验、离线重命名和删除当前项后的行为差异。

| 职责 | 实施边界 |
| --- | --- |
| 共享数据与契约 | 统一 D1 的设置、档案、默认值、索引读写和按 ID 查询。统一操作参数、结果、错误原因及状态快照，更新 [UI 宿主契约](../ui/src/ui/host.ts)、宿主适配器、预览夹具和测试。 |
| 共享配置操作 | 新增、导入、编辑、预览、更新、切换和删除共用 [C1](#rc2-c1-保存切换与恢复) 的业务判断。手动和自动更新走同一路径。统一决定何时校验、是否影响运行配置、何时提交索引及失败时恢复哪些状态。 |
| 共享订阅处理 | 复用 [internal/configuration](../internal/configuration) 的下载与覆盖能力。N1–N5 的来源判断、节点转换、模板合成和订阅信息解析只实现一次。按目标平台选模板，按宿主能力应用覆盖。 |
| Windows 适配 | 负责用户与服务目录权限、服务通信、临时配置交付、内核校验与启停、系统代理恢复、窗口与托盘。 |
| Debian、OpenWrt 适配 | 负责文件权限与设备锁、WebUI 认证和 worker 通信、持久配置替换与恢复、内核校验与启停。systemd、UCI 和 procd 差异保留在平台层。 |

从现有代码提取可跨平台编译的逻辑。保留各宿主的输入校验、权限检查、并发保护和故障恢复。Windows GUI、WebUI、CLI 和 TUI 接入后移除重复业务分支。用[共享后端验收清单](RC_2_PROGRESS.md#共享后端验收清单)核对同一操作在各入口的结果。

## RC2-D3 CLI 命令体系重构

**P0，待实施。** Debian 与 OpenWrt 共用 [CLI 入口](../cmd/cli/main.go)。日常管理采用 `sing-man <对象> <操作> [参数]`，调用 D2 的共享业务逻辑。下表省略 `sing-man` 前缀，列出 RC 2 目标语法，当前版本仍使用[现行命令](SERVER.md)。

| 对象 | RC 2 公开命令 | 现有入口与调整 |
| --- | --- | --- |
| 根命令 | `init`、`status`、`version`、`--version`、`-h`、`--help` | 保留初始化、整体状态、版本和帮助。无参数时交互终端进入 TUI，非交互环境打印帮助。 |
| `app` | `app update [--version VERSION]`、`app update-status`、`app uninstall` | 替换 `update app VERSION`、`update-status app`、`uninstall`。未指定版本时按应用更新渠道选择最新合格版本。卸载前说明清除范围。 |
| `core` | `core install`、`core update`、`core uninstall`、`core update-status` | 替换 `install-core`、`install-core --upgrade`、`uninstall-core`、`update-status core`。安装和更新保留 `--preview`、`--direct`，卸载保留 `--direct`。 |
| `core` | `core start`、`core stop`、`core restart`、`core enable`、`core disable`、`core status`、`core logs` | 管理 sing-box。新增独立状态查询，区分内核运行与开机启动。 |
| `webui` | `webui enable`、`webui disable`、`webui start`、`webui stop`、`webui restart`、`webui status` | 原顶层服务操作归入 WebUI。功能开关、临时启停和开机启动分别处理，见下文。 |
| `webui` | `webui listen --bind IP:PORT [--names NAMES]`、`webui passwd [--username NAME]`、`webui reset` | 替换 `listen`、`passwd`、`passwd --reset`。首次设置并入 `init`，保留绑定、主机名和通过标准输入设置初始密码的能力。`reset` 仅重置 WebUI 凭据。 |
| `config` | `config list`、`config show ID`、`config check ID`、`config use ID`、`config update ID`、`config remove ID` | 按档案 ID 管理，查看和检查不切换当前项。更新仅用于两种订阅，删除遵循 C1。 |
| `config` | `config import FILE`、`config add --type subscription --name NAME`、`config add --type nodes --name NAME`、`config edit ID` | 本地导入与两种订阅对应 N1。按来源编辑，已有活动项时新增只保存。订阅地址通过交互或标准输入传递。 |
| `override` | `override enable`、`override disable`、`override status`、`override ports all`、`override ports config`、`override log LEVEL` | 用 `enable/disable` 替换 `on/off`，新增状态查询。保留 WebUI 启用条件及 `log default` 恢复默认级别的语义。 |

### 服务状态与自动化

- `init` 保留 `--webui=true|false` 和无人值守初始化能力。日常用 `webui enable/disable` 控制功能可用性，`start/stop/restart` 只作用于 WebUI 和 worker 的当前运行状态。原顶层 `enable/disable` 的开机启动控制单列为 `webui autostart enable|disable`，避免与功能开关混淆。状态输出分别展示三项。
- 原 `health [--url]` 的就绪检查、退出码及管理地址输出由 `webui status --wait [--url]` 承接。普通状态查询无需等待。监听修改失败应恢复，修改或重置凭据后旧会话失效。
- 根、对象和操作三级均提供帮助。明确必选参数和互斥选项，校验失败不得执行操作。非交互模式缺少必要输入时明确报错，不等待终端。结果写标准输出，诊断写标准错误，统一并记录退出码。密码与订阅地址不进入命令行参数、帮助示例或诊断日志。
- 保留隐藏的 `serve`、`worker`、`boot`、`prepare-uninstall`、`apply-update`，核对 systemd、procd、软件包钩子和更新任务的调用。移除重复公开别名，发布说明列出破坏性变更及替代命令。同步修改仓库脚本、自动化测试、错误提示、README 和服务端指南。

## RC2-D4 安装脚本与职责收束

**P1，待实施。** [安装器](../shell/installer/main.sh)仅负责 Sing Man 安装和卸载。日常应用更新、内核运维、配置、WebUI 和凭据管理由 Go 后端负责。安装器不增加第二套内核下载或管理逻辑。

- 安装脚本的交互和非交互输出遵循[简洁英文规范](DEVELOPMENT.md#脚本开发)。交互执行 `sh install-sing-man.sh` 时菜单使用 `1. Install`、`2. Install preview`、`3. Uninstall`、`0. Exit`。安装默认直连，加速提示使用 `Enable download acceleration? [y/N]`。无终端且未指定动作时提示 `Specify install or uninstall.`。
- 非交互安装使用 `sh install-sing-man.sh install`。在线安装支持 `--preview`、`--version VERSION` 和互斥的 `--accelerate`、`--direct`。本地安装使用 `--file PACKAGE`，保留配套 `--manifest`、`--signature`。区分脚本自身的 `--version` 与指定安装版本。帮助列全参数，拒绝冲突、缺值及卸载时误传安装参数。
- 保留磁盘预检、设备锁、包与清单验签、同版重装和拒绝降级。按 D1 核对设置与回退路径，按 D3 调整 WebUI 重启命令和失败提示。安装完成后交互终端调用 `sing-man`，非交互调用 `sing-man init`。
- `sh install-sing-man.sh uninstall` 优先交给 `sing-man app uninstall`。程序缺失时保留受限清理路径，若接管状态或启动项尚未恢复则停止并提示修复。后端返回失败时不得绕过设备锁或恢复检查继续清理。不得连带卸载 sing-box。
- 修改脚本源后按[脚本开发规范](DEVELOPMENT.md#脚本开发)重建分发脚本并核对内容。D3 命令切换与 D4 脚本交付需在同一候选包中验收。

## RC2-N1 三种配置来源

共享下拉选单按下表顺序展示。索引、命令和状态快照使用同一 `source` 字段。CLI 和 TUI 沿用相同语义。两种订阅都使用 HTTPS 地址，由用户明确选择处理方式，不能根据响应格式自动切换来源。

| 配置类型 | `source` | 保存到档案的内容 | 更新行为 |
| --- | --- | --- | --- |
| 本地配置 | `local` | 导入的 JSON 原文或用户保存的编辑结果 | 手动编辑或替换 |
| 订阅配置 | `subscription` | 服务商提供的完整 sing-box JSON 原文 | 重新下载完整配置，保留其 DNS、路由和面板设置 |
| 订阅节点 | `nodes` | 有效节点与内置平台模板合成的完整 JSON | 重新提取节点并合成，使用内置面板选节点 |

## RC2-N2 共享节点转换器

参考 `sing-sub` 的 `worker/domain/subscription/converter.ts` 和 `outbound.ts`，三端共用一份 Go 实现。转换在 Sing Man 后端完成，无需外部转换服务。

- 两种订阅复用[共享下载组件](../internal/configuration/subscription.go)，仅连接公网 HTTPS，重定向逐跳校验，TLS 使用系统信任库。RC 2 计划移除 Linux 私网订阅白名单与额外 CA 支持，停止读取 `/etc/sing-man/subscription-hosts` 和 `/etc/sing-man/subscription-ca.crt`，不删除已有文件。实施时同步更新服务端指南。保留超时和大小限制。
- 将格式检查放在下载之后。完整配置严格要求 JSON，节点模式识别 sing-box JSON、Clash YAML、Base64 订阅及 URI 列表。限制解码后大小，验证服务商按 User-Agent 返回不同内容的情况。
- 仅按协议允许的字段重建可独立连接的代理节点，保留认证、TLS 和传输参数。跳过分组、直连、桥接、依赖其他出站的链式节点及无效条目。丢弃来源中的 `domain_resolver` 引用，不带入服务商的入站、DNS、路由、面板或下载规则。
- 节点重名或与模板保留标签冲突时稳定去重，同步生成选择器成员列表。返回有效与跳过数量。无有效节点时拒绝保存或更新。

## RC2-N3 两份内置模板

以提供的 `win.json` 和 `linux.json` 为参考，随 Go 后端内嵌 `windows.json` 和 `linux.json`，Debian 与 OpenWrt 共用后者。只对内置模板改名，用户的本地配置和完整订阅保持原标签。

| 示例标签 | 内置标签 | 用途 |
| --- | --- | --- |
| `DR` | `direct` | 两端通用的普通直连 |
| `MR` | `proxy` | 两端通用的代理选择器，成员仅含转换成功的节点 |
| `BR` | `bridge` | Windows TUN 三层直连，保留 `preferred_by` 匹配和后续普通直连规则 |

用户只需理解「直连」和「代理」两种策略。`bridge` 不作为第三种策略或可选节点。Linux 保留 `auto_redirect` 与 `bypass`。两份模板保留 TUN、Mixed 和现有入站、端口及日志覆盖所需的规则结构。

- 移除 `VLAN`、`RR`、`JP`、`dns-jp`、个人网段、站点特例和无引用规则集。取消独立的 `GLOBAL` 选择器，全局代理模式直接引用 `proxy`。同步更新嵌套规则、`preferred_by`、DNS 出站、规则下载客户端及默认出口。
- 规则模式下私有地址与中国大陆域名、IP 直连，其余默认代理。保留 DNS 劫持、嗅探及直连、全局模式。使用 `dns-direct` 和 `dns-proxy`，节点域名通过直连 DNS 解析，避免启动时依赖尚未建立的代理。保留原模板的端口旁路及[不限端口覆盖](DEVELOPMENT.md#不限端口覆盖)行为。

## RC2-N4 合成与更新

按运行平台取模板并填入节点，检查所有出站、DNS 和规则集引用，再走 C1 的覆盖、内核校验与提交过程。仅保存合成配置，不另存服务商的节点订阅响应。应用升级、重启和切换沿用已保存配置，直到下次成功更新订阅才采用新版模板。更新失败保留上次可用配置与节点列表。

## RC2-N5 订阅信息

节点模式显示有效节点数和本次跳过数量。两种订阅均可从响应头 `Subscription-Userinfo` 获取已用流量、总量和到期时间。缺失或无效的字段隐藏，不影响配置更新。仅在配置提交成功后刷新对应信息。

## RC2-C1 保存、切换与恢复

**原问题**　Windows 保存非活动订阅 `test` 后，停核切换时报 `initialize outbound[9]: domain resolver not found: local`。界面只管理活动配置，导致无法修复或删除 `test`。删除当前配置时自动选中首个剩余条目也可能触发同一错误。

现有 [Windows 生效逻辑](../cmd/gui/core_windows.go) 仅在活动配置或覆盖变化时校验。复用 [Linux 保存前校验](../internal/manager/profiles.go) 的规则，覆盖新增、导入、替换、修改订阅地址及手动和自动更新。

| 操作 | 目标行为 |
| --- | --- |
| 下载或导入 | 先在临时位置按目标覆盖和宿主规则生成候选配置，以当前内核校验。失败不新增条目、不覆盖原文。缺少内核时提示安装，禁止把未校验内容记为可用。 |
| 首份与后续新增 | 首份有效配置可设为当前配置，保持停核。已有当前配置时仅保存，切换由用户明确触发。 |
| 重命名 | 只改索引，断网可用，不下载、不重启、不改变更新时间。 |
| 更新或替换 | 按 ID 操作。非活动配置不影响运行；当前配置通过校验后按原运行状态应用。下载、写入或应用失败保留旧地址、原文、时间、活动 ID 和原运行状态。 |
| 切换与启动 | 停核和运行中均重新校验，失败保留原选择。内核升级、覆盖变化或外部修改导致失效时仍允许管理。 |
| 删除 | 非活动配置可独立删除。删除当前配置需先停核，删除后允许无活动配置，不自动选择其他条目。 |

## RC2-U1 配置管理与错误反馈

主界面保留快速切换，设置页改为配置列表。每行展示名称、来源、更新时间、当前使用标识和异常状态。点击名称预览，点击「使用」才切换。每行可独立预览、编辑、更新订阅和删除。隐藏本地配置的订阅更新入口。覆盖区标明当前作用的配置。

共享 [配置操作组件](../ui/src/ui/ProfileConfiguration.tsx) 按目标 ID 打开，提交前确认目标仍存在。CLI、TUI、WebUI 与 Windows 对相同操作执行同一规则。时间与「更新」按钮分开显示。区分「本次更新失败，继续使用旧配置」与「当前内容无效」，就地展示可读原因、脱敏详情和修复入口。

## RC2-U2 只读预览与文件位置

- 移除[预览中临时打开其他文件](../ui/src/ui/ConfigurationContent.tsx)的入口。显示真实来源，默认格式化，支持查看未格式化内容、复制和放大。格式化失败仍能查看可读原文。
- 本地和完整订阅显示「原始配置」，订阅节点显示「合成配置」。仅在可确认时提供「实际生效配置」，停核或未应用时明确标注。过滤运行时生成的密钥，复制与显示范围一致。
- Windows「打开文件所在位置」选中对应档案 JSON。WebUI 提供鉴权下载同一文件并显示服务器路径，CLI/TUI 可查看路径。服务端仅按配置 ID 读取。应用设置提供数据与配置目录入口，受保护的工作目录仅显示路径。

## RC2-U3 新建、编辑与退出

- 新建和编辑共用 N1 的三项下拉选单。选中「订阅节点」时提示「仅提取代理节点，使用内置模板和面板」。切换来源保留各自草稿。两种订阅均编辑名称与地址，本地配置支持导入、替换和编辑 JSON。WebUI 文件来自浏览器上传，禁止传入服务器任意路径。保存前说明更换来源的影响。
- 按实际操作显示「保存」「下载并保存」或「保存并应用」。显示下载、校验、保存进度，防止重复提交。失败保留输入并定位错误。
- 有修改时，取消、Esc、关闭弹窗及真正退出统一提供「取消」「不保存」「保存」。默认焦点放在安全操作；Esc 返回编辑。保存成功再执行原操作，保存失败保留草稿。无修改直接关闭。
- Windows 先确定关闭意图。最小化到托盘保留内存草稿，恢复窗口后继续编辑。标题栏、Alt+F4、托盘退出均覆盖。WebUI 站内离开使用共享确认，刷新和关页使用浏览器原生未保存提示。敏感草稿不写入浏览器持久存储。
- 复用 `ui/` 控件及 [界面规范](UI_DESIGN.md)，覆盖窄屏、放大文字、键盘操作、焦点恢复和中英文文案。

## RC2-P1 面板与服务

本地配置和完整订阅保留已有面板。订阅节点统一由宿主提供内置面板，通过 `proxy` 选择节点。模板不写死示例面板端口或密钥。Linux 仅在 WebUI 已启用且能通过现有认证代理安全访问时补齐面板。内核端监听回环地址，不新增对外裸露的管理端口。无法满足时显示原因，保持原配置。验证面板资源、偏好、下载失败重试和内核重启后的重连。

## RC2-R1 发行与更新

- [发布工作流](../.github/workflows/release.yml) 由推送到 `main` 触发。当前 `VERSION` 仍为 `0.1.0`，开发期间保留在 `dev`。合入前确认版本为 `0.1.0-rc.2`，避免重新发布已撤回版本。
- 核查 GitHub 最新正式版、预发行发现、安装脚本和 `release-metadata` 分支残留。确认撤回包不会再被选中，稳定渠道无正式版时给出明确提示，预览渠道按预期识别 RC 2。
- `0.1.0-rc.2` 低于已撤回的 `0.1.0`，不提供自动降级。RC 1 同样不承诺旧数据可直接使用。发布说明写明备份与全新安装步骤，验证旧客户端不会无提示更新并损坏数据。未来复用正式版本号前复核同版本包识别、签名和缓存。
- 按[发布规范](DEVELOPMENT.md#发布)验收安装与更新。使用可编辑预发行，公开附件仅含三平台安装包。签名清单与索引通过仓库或 CI 交付。
