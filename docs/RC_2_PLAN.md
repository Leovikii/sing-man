# 0.1.0-rc.2 开发方案

2026-12-17 · **试用反馈已实施；全仓审计修复与 TUI 对齐已实施，验证范围见台账** · [验收台账](RC_2_PROGRESS.md) · [开发规范](DEVELOPMENT.md) · [原发行验收记录](https://github.com/Leovikii/sing-man/blob/c3060593c44375447e500c0d32150a22e8abb76f/docs/V0_1_0_PROGRESS.md)

维护者已手动删除原正式版 GitHub Release 和标签 `v0.1.0`。沿用当前 `dev` 代码（起点 `c306059`），保留 RC 1 之后的全部修复。原 0.1.1 草案并入本方案。下一次交付为预发行 `0.1.0-rc.2`，验收后再决定是否需要 RC 3。

## 范围与边界

- Windows、Debian、OpenWrt 共用配置原文、索引字段、校验和操作规则。宿主负责路径、权限、服务控制和界面可用能力。共享契约、适配器、预览夹具和测试同步更新。
- 按首版实现，只读写当前数据结构，不探测、迁移或清理旧数据。配置操作失败时保留事务恢复。
- 先确定 D1 数据结构与 D2 共享契约，再将配置操作和订阅处理接入共享后端，最后完成共享界面、宿主验收与预发行。发布前同步更新界面规范、使用说明和变更日志。

### 界面与文案

- RC 2 所有界面改动遵循[前端设计规范](UI_DESIGN.md)，尤其是[文案规范](UI_DESIGN.md#文案规范)。Windows GUI 与 WebUI 共用 `ui/` 的控件和中英文文案。复用已有术语和译文，界面统一称「配置」，避免混用开发文档中的「档案」。配置覆盖枚举保留原文。
- 标题写任务或状态，按钮写实际动作，开关说明开启后的效果。上下文明确时省略重复对象，独立菜单和读屏名称补全对象。只保留影响用户决定或操作的说明。安装脚本的英文要求仅适用于脚本自身。
- 配置操作以宿主确认的结果为准。正常操作由界面变化反馈，避免为每个步骤和结果单独写提示。确需用户处理时就近报错，技术细节写入脱敏日志。具体取舍见[配置流程与新增文案审计](#配置流程与新增文案审计)。

### Windows 试用反馈

本轮实施下表、文案审计及[试用反馈实施范围](#试用反馈实施范围)。冲突时以只读预览、取消配置数量限制和删除成功提示三项专项要求为准。

| 编号 | 试用发现 | 调整 |
| --- | --- | --- |
| 1 | 新建时空表单默认禁用「保存」，切换到节点后按钮却可点击。切换来源被算作修改，提交仍会被必填校验拦截。 | 两种远程来源共用必填判断，见 U3。 |
| 2 | 两个来源的名称和长说明难以区分。 | 统一为「远程配置」「远程节点」，说明见 N1。 |
| 3 | 保存按钮随下载与运行状态改变文字。 | 统一用「保存」，不另弹成功提示。 |
| 4 | 更新是文字按钮，编辑、删除是图标，两处操作组各自排版。 | 设置页与控制面板直接复用同一组三个图标，整组与「新建配置」等宽，见 U1。 |
| 5 | 「节点 37 · 已跳过 8」易被理解为丢了 8 个节点。 | 核对计数口径，见 N5。仅显示有效节点数。 |
| 6 | 设置页只能点配置名预览，控制面板没有预览按钮。 | 两处恢复可见的独立预览按钮，见 U2。 |
| 7 | 覆盖区重复显示「当前配置 · 名称」。 | 下拉选单展示当前项。 |
| 8 | 常规区逐行展示三个完整路径，工作目录缺少打开入口。 | 工作目录归内核，数据目录归常规，见 D1。 |
| 9 | 其他重复信息和不必要的操作。 | 见[文案审计](#界面文案审计)及[简化建议](#试用反馈实施范围)。 |

### 界面文案审计

2026-12-16，基于当前 RC 2 源码和 Windows 试用截图。以下是调整前的审计基线。检查了共享界面、宿主、托盘、TUI、中英文资源和相关断言。共 **18 行**生产代码使用 `·` 拼接文案，分布在 6 个文件。按代码行计数，多个分支可能生成同一条提示。译文、测试、注释和密码掩码不重复计入。

#### Windows 托盘

[托盘提示](../cmd/gui/main_windows.go)统一使用单行「品牌 - 状态」。半角连字符两侧各留一个空格。提示只显示启停状态，运行模式由托盘图标区分。

| 状态 | 中文 | 英文 |
| --- | --- | --- |
| 已停止 | Sing Man - 已停止 | Sing Man - Stopped |
| 运行中 | Sing Man - 运行中 | Sing Man - Running |

切换语言或启停内核后同步刷新提示。

#### 共享界面与读屏

| 位置 | 审计发现 | 建议 |
| --- | --- | --- |
| [配置列表](../ui/src/ui/ProfileConfiguration.tsx) | 来源、上次更新、节点数、跳过数、已用、总量、到期日最多拼成七项。 | 名称为主行。次行把「远程节点」与「37 个节点」作为独立字段，更新时间独立显示，窄屏自然换行。用量与到期日留在预览之外。完整配置省略节点统计。 |
| [配置覆盖](../ui/src/ui/ProfileConfiguration.tsx) | 「当前配置 · sfw」重复列表标识。 | 按反馈第 7 项删除整行，开关下直接显示覆盖选项。 |
| [预览和编辑](../ui/src/ui/ProfileConfiguration.tsx) | 「sfw · 预览」把任务放在长名称后面。[共享弹窗](../ui/src/ui/ProductDialog.tsx)还会将整串标题作为悬浮提示。 | 共用弹窗与页签，预览正文仅展示格式化 JSON。 |
| [预发行开关](../ui/src/ui/ServiceHostWindow.tsx) | 两处读屏名称拼成「包含预发行版 · Sing Man」或「包含预发行版 · sing-box」。 | 可见标签保留「包含预发行版」，读屏直接复用[现有译文](../ui/management.zh-Hans.json)「包含 Sing Man 预发行版」「包含 sing-box 预发行版」。 |
| [版本播报](../ui/src/ui/UpdateAction.tsx) | 「有可用更新 · 版本号」是[隐藏播报](../ui/src/styles.css)，按钮本身也包含目标版本。 | 用完整的本地化句子播报一次，如「Sing Man 可更新到 {version}」。焦点回到按钮时避免再次附读同一版本，保留当前版本和失败原因。 |

另查到三处重复悬浮提示。[顶栏状态](../ui/src/ui/ServiceShell.tsx)、[下拉选值](../ui/src/ui/Select.tsx)与弹窗标题总是把可见文字再放入 `title`。仅在实际截断时补全，保留图标按钮的动作提示、禁用原因及「再次检查」等补充信息。

#### TUI

| 位置 | 审计发现 | 建议 |
| --- | --- | --- |
| [配置行与详情](../cmd/cli/tui_pages.go) | 3 行分别拼接名称与来源、节点与跳过数、用量与到期日。 | 列表优先名称和当前标记，时间单独对齐。选中项按字段显示来源、节点数、用量和到期日，缺失值不占行。 |
| [更新失败](../cmd/cli/tui_pages.go) | 「对象: 失败 · 原因」在窄终端容易截掉原因。 | 按操作写「sing-box 更新失败」或「Sing Man 检查失败」。下一行只给可操作的脱敏原因，技术细节留在日志。 |
| [底部按键提示](../cmd/cli/tui_layout.go) | 主界面、对话框和分页器各有一条长串，整行裁切时末尾的退出键可能消失。 | 以间距分组按键与动作，按场景和可用列宽取舍。先保留确认与退出或返回，再显示移动、切页、滚动等辅助提示。中英文分别按终端显示宽度计算。 |

实施时同步调整[配置标题断言](../cmd/cli/tests/profile-copy.cjs)、[终端详情断言](../cmd/cli/main_test.go)和[按键译文](../ui/management.zh-Hans.json)。检查字段、状态、焦点和可访问名称，避免把特定连接符写成验收条件。

### 配置流程与新增文案审计

**调整前基线。** 对比 `f6061e2` 与试用前工作区，[前端词库](../ui/src/ui/translations.ts)新增 43 个英文键。首张截图覆盖第 34–61 行，补充截图覆盖第 50–74 行。两图有重叠，以下按词条所在行去重。下表行号仅对应当时的截图。

#### 截图逐项处理

| 行号 | 数量 | 用途 | 建议 |
| --- | ---: | --- | --- |
| 34–36、58–60 | 6 | 配置无效、没有可用节点、配置已删除、编辑冲突、更新失败、读取失败 | 按下表保留能改变下一步操作的原因。相同原因只维护一份译文。 |
| 37 | 1 | 配置数量限制提示 | 随[配置数量限制](#取消配置数量限制)一并删除。 |
| 38、51–54 | 5 | 保存成功、两种保存按钮、两种过程说明 | 去掉独立成功提示和四个流程变体。统一用现有「保存」，提交时只显示忙碌状态。 |
| 39–42 | 4 | 三个目录和「打开」 | 只留「数据目录」「工作目录」「打开」，按 D1 分区。 |
| 43、55 | 2 | 保存修改、不保存 | 删除，弹窗内只提示「未保存」。 |
| 44、50 | 2 | 配置来源、使用 | 只保留来源字段，选中即切换。 |
| 45–49 | 5 | 节点、已跳过、已用、总量、到期 | 与[共享词库](../ui/management.zh-Hans.json)完全重复，移除前端副本。列表省略跳过数，保留转换统计。 |
| 56–57 | 2 | 节点说明、替换来源提醒 | 按 N1 使用「下载完整配置」「仅导入节点」。仅编辑已有配置且切换来源时提示「将替换原配置」，切回原来源即消失，不再弹第二次确认。 |
| 61–65、69 | 6 | 实际生效配置、合成配置、原始配置、无法确认实际生效配置、未生效、已保存的配置 | 删除全部标签、状态判断及原文与运行态切换逻辑。 |
| 66–68 | 3 | 打开文件所在位置、打开失败、下载配置文件 | 删除预览里的文件操作与反馈，应用设置的目录入口独立保留。 |
| 70–74 | 5 | 格式化、查看原文、还原大小、放大、复制失败 | 删除工具栏、对应状态与复制回调。自动格式化，使用系统选取复制。 |

**补充截图结论。** 第 50–74 行共 25 项。第 51–54 行的 4 项保存变体与第 61–74 行的 14 项预览专用文案可整项删除，共 18 项。另删除「使用」「不保存」，保留必要的错误反馈，缩短来源说明。删除词条时同步删除产生它们的分支，避免界面回退到英文。

**「合成配置」的来源。** 原预览组件根据来源给同一份已保存的 JSON 加标签。远程节点需要[提取节点并填入平台模板](../internal/configuration/subscription.go)，才能得到包含入站、DNS 和路由的完整配置。[保存逻辑](../internal/configuration/profile.go)只保存这一份结果，没有额外的「合成配置」文件。删除显示标签和预览分支，保留节点导入与更新。远程配置直接校验并保存服务商原文。

[翻译入口](../ui/src/ui/translations.ts)已加载共享词库。全表有 19 项英文键和中文值完全相同，包含截图中的 5 项。另有 `Loading…`、`System`、`Color scheme` 三个同键异译项，需按语境核对，避免批量删除改变含义。

#### 简化操作流程

1. **新建和编辑**。填完必填项后点击一次「保存」。下载、转换、校验、写入和必要的应用由后端连续完成。原按钮显示忙碌并防重复提交，不逐步提示。成功关闭编辑器并刷新列表，失败保留草稿和焦点。仅改名仍走离线保存。
2. **切换和更新**。成功后只刷新当前标记、更新时间或节点数，控制面板同步选中项。运行和停核均不增加成功文案，不再显示「配置已保存，下次启动生效」或任何缩写。停核时保持停止，运行时沿用既定应用与失败回退规则。
3. **删除和退出**。删除确认一次，删除成功后移除选项。草稿按 U3 处理。
4. **反馈位置**。字段问题放在字段下，操作失败放在对应行或弹窗内。同一失败只出现一次，不再叠加全局通知。重试复用原操作。成功后清除错误，键盘焦点回到可用控件，读屏仍能获知处理结果。

#### 删除配置成功提示

截图红框来自[配置列表](../ui/src/ui/ProfileConfiguration.tsx)。更新和切换共用同一个结果分支，停核时更新当前项会写入一段持续显示的文字。删除整行，不用通知、短句或其他位置的提示替代。

- **列表**。删除 `result.message` 及对应的 `feedback.message` 状态行。提交期间原控件显示忙碌，成功清除旧错误，失败保留按 ID 定位的错误与重试。更新时间仅在真正更新后变化。
- **保存**。删除[宿主窗口](../ui/src/ui/ServiceHostWindow.tsx)中仅为选择成功文案而比较活动 ID、来源、地址和运行状态的分支及成功通知。继续等待后端确认，失败不得关闭编辑器或执行退出。
- **控制面板**。在[快捷更新](../ui/src/ui/ProfileConfiguration.tsx)中取消两秒成功状态、计时器和「已更新」变体，成功直接恢复原图标。移除[读屏播报](../ui/src/ui/ServiceShell.tsx)中按运行状态拼接启动说明的分支，保留必要的控件状态和错误播报。
- **词库与示例**。清理[两种启动提示](../ui/src/ui/translations.ts)及仅用于成功提示的中英文键。[模拟宿主](../ui/src/preview/model.ts)同步取消更新成功通知，核对[消息表](../ui/src/ui/text.ts)中 `configStaged`、`configApplied` 和 `profileUpdated` 的引用。保留真实操作日志和失败原因。运行中修改入站后确需重启的提示另行处理。

#### 何时需要专门报错

| 情况 | 最少反馈与操作 |
| --- | --- |
| 名称或地址为空 | 标明必填并禁用保存，不另弹错。格式、长度或大小不符时只指出需要修正的字段及限制。 |
| 内核缺失 | 复用安装入口。就近已有安装操作时不再提示「请先安装 sing-box」。允许离线改名和删除。 |
| 配置无效或节点提取为空 | 分别用「配置无效」「没有可用节点」。前者检查内容，后者检查来源或地址。保留编辑入口。 |
| 读取或下载失败 | 分别用「读取配置失败」「配置下载失败」。复用重试，不将文件缺失、网络错误误报为内容无效。 |
| 并发更改或删除 | 保留草稿，阻止覆盖。目标已变更时提示「配置已更改，请重新打开」，已删除时提示「配置已删除」。删除确认中避免出现「重新打开后编辑」。 |
| 更新或应用失败 | 有具体原因优先显示原因。仅确认原配置仍在运行且结果不明显时补充「仍在使用原配置」。恢复失败须明确提示并给出恢复入口。其他未知错误复用现有失败提示，保留脱敏日志。 |

[命令处理](../ui/src/ui/useHost.ts)复用[错误映射](../ui/src/ui/host.ts)。编辑器和列表在操作处显示失败原因，控制面板复用宿主反馈。避免同时弹出相同通知。

### 试用反馈实施范围

| 位置 | 实施结果 |
| --- | --- |
| 配置列表 | [详情行](../ui/src/ui/ProfileConfiguration.tsx)分字段显示来源、更新时间和远程节点的有效数量。用量与到期日不进入预览，取消常驻跳过数，零有效节点仍直接报错。 |
| 预览入口 | 两处在下拉框旁直接进入同一配置弹窗的预览页。 |
| 预览内容 | 已确认仅显示可选取复制的格式化 JSON，按 [U2](#rc2-u2-只读预览) 执行。 |
| 保存过程 | 统一用「保存」，按钮内显示忙碌，成功刷新界面。见[流程审计](#配置流程与新增文案审计)。 |
| 目录清理 | 两个入口分别清空对应目录。先停核，确认后执行，程序和内核均保留。见[目录入口](#目录入口)。 |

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

### 目录入口

「应用设置 → 内核」放「工作目录」，「应用设置 → 常规」放「数据目录」。移除独立的「配置目录」行和预览中的单文件定位。两行都只显示名称，右侧依次放「清理」图标和「打开」按钮。清理复用删除操作的共享图标按钮与确认规范，名称明确目标目录。两项操作均需先停核，更新或事务未完成时拒绝执行。确认框说明影响范围，取消不改变数据。

- **清理工作目录**。删除目录下所有文件与子目录，包括规则集、缓存数据库、面板和自定义文件。保留内核程序、目录权限、Sing Man 设置及配置列表。Windows 只处理当前用户的服务工作目录。Linux 仅允许专用的 `/var/lib/sing-box` 或 `/usr/share/sing-box`，拒绝自定义共享路径、挂载点和包含生效配置的工作目录。目录外的系统配置不在清理范围内。
- **清理数据目录**。清空设置、配置原文与索引、登录凭据、运行记录和维护数据。Windows 先恢复系统代理、关闭程序自启并退出，释放 WebView2 后清空用户数据。Linux 先交还内核接管前的配置，再关闭 WebUI 与自启，清空管理目录、状态和运行目录。安装验签公钥属于程序安装材料。再次启动时按首次使用初始化。
- 两项操作彼此独立，均不可撤销。保留程序文件及服务注册。清理目标由宿主确定，客户端不能指定任意路径。TUI 在内核和应用设置页分别提供清理确认。

Windows GUI 的「打开」调用文件管理器，按当前用户权限访问，不能为打开受保护目录放宽权限。其他平台弹窗显示实际路径，可选取和复制。由宿主解析目录类型，禁止客户端传入任意文件系统路径。

### 备份与一致性

- 备份时一并保留索引及其引用的 JSON 文件。仅按索引和合法 UUID 定位档案，禁止用显示名称拼接路径或把 `index.json` 当作配置加载。跨平台使用节点订阅时，按目标平台模板重新合成并校验后再启用。普通同平台重启和升级遵循 [N4](#rc2-n4-合成与更新)。

- 原文和索引可能含凭据。Windows 沿用用户目录权限，Linux 原文目录 `0700`、文件 `0600`。复用安全读写，防止路径越界和链接替换。日志、错误提示及验收材料不记录完整订阅地址、密钥或节点凭据。
- 复用临时写入与事务恢复，保证原文、索引和生效配置一致。覆盖前检查外部改动，遇到冲突提示重新加载。单份文件缺失或损坏时仍可管理其条目和其余配置。

## RC2-D2 共享后端重构

**P0，实施中。** Windows 的 [configure](../cmd/gui/backend_windows.go) 和 [applyState](../cmd/gui/core_windows.go) 与 Linux 的 [manageProfile](../internal/manager/profiles.go) 和 [applyConfiguration](../internal/manager/configuration.go) 分别决定何时下载、校验和切换。RC 2 将这些共同决策收束到同一份 Go 实现，消除非活动配置保存前校验、离线重命名和删除当前项后的行为差异。

| 职责 | 实施边界 |
| --- | --- |
| 共享数据与契约 | 统一 D1 的设置、档案、默认值、索引读写和按 ID 查询。统一操作参数、结果、错误原因及状态快照，更新 [UI 宿主契约](../ui/src/ui/host.ts)、宿主适配器、预览夹具和测试。 |
| 共享配置操作 | 新增、导入、编辑、预览、更新、切换和删除共用 [C1](#rc2-c1-保存切换与恢复) 的业务判断。手动和自动更新走同一路径。统一决定何时校验、是否影响运行配置、何时提交索引及失败时恢复哪些状态。 |
| 共享订阅处理 | 复用 [internal/configuration](../internal/configuration) 的下载与覆盖能力。N1–N5 的来源判断、节点转换、模板合成和订阅信息解析只实现一次。按目标平台选模板，按宿主能力应用覆盖。 |
| Windows 适配 | 负责用户与服务目录权限、服务通信、临时配置交付、内核校验与启停、系统代理恢复、窗口与托盘。 |
| Debian、OpenWrt 适配 | 负责文件权限与设备锁、WebUI 认证和 worker 通信、持久配置替换与恢复、内核校验与启停。systemd、UCI 和 procd 差异保留在平台层。 |

从现有代码提取可跨平台编译的逻辑。保留各宿主的输入校验、权限检查、并发保护和故障恢复。Windows GUI、WebUI、CLI 和 TUI 接入后移除重复业务分支。用[共享后端验收清单](RC_2_PROGRESS.md#共享后端验收清单)核对同一操作在各入口的结果。

## RC2-D3 CLI 命令体系重构

**P0，实施中。** Debian 与 OpenWrt 共用 [CLI 入口](../cmd/cli/main.go)。日常管理采用 `sing-man <对象> <操作> [参数]`，调用 D2 的共享业务逻辑。下表省略 `sing-man` 前缀。完整用法见[服务端指南](SERVER.md)。

| 对象 | RC 2 公开命令 | 现有入口与调整 |
| --- | --- | --- |
| 根命令 | `init`、`status`、`version`、`--version`、`-h`、`--help` | 保留初始化、整体状态、版本和帮助。交互终端首次启动按平台默认值初始化，进入 TUI 内核页，WebUI 页不重复确认关闭，非交互环境打印帮助。 |
| `app` | `app update [--version VERSION]`、`app update-status`、`app uninstall` | 替换 `update app VERSION`、`update-status app`、`uninstall`。未指定版本时按应用更新渠道选择最新合格版本。卸载前说明清除范围。 |
| `core` | `core install`、`core update`、`core uninstall`、`core update-status` | 替换 `install-core`、`install-core --upgrade`、`uninstall-core`、`update-status core`。安装和更新保留 `--preview`、`--direct`，卸载保留 `--direct`。 |
| `core` | `core start`、`core stop`、`core restart`、`core enable`、`core disable`、`core status`、`core logs` | 管理 sing-box。新增独立状态查询，区分内核运行与开机启动。 |
| `webui` | `webui enable`、`webui disable`、`webui start`、`webui stop`、`webui restart`、`webui status` | 原顶层服务操作归入 WebUI。功能开关、临时启停和开机启动分别处理，见下文。 |
| `webui` | `webui listen --bind IP:PORT [--names NAMES]`、`webui passwd [--username NAME]`、`webui reset` | 替换 `listen`、`passwd`、`passwd --reset`。首次设置并入 `init`，保留绑定、主机名和通过标准输入设置初始密码的能力。`reset` 仅重置 WebUI 凭据。 |
| `config` | `config list`、`config show ID`、`config check ID`、`config use ID`、`config update ID`、`config remove ID` | 按档案 ID 管理，查看和检查不切换当前项。更新仅用于两种订阅，删除遵循 C1。 |
| `config` | `config import FILE`、`config add --type subscription --name NAME`、`config add --type nodes --name NAME`、`config edit ID` | 本地导入与两种订阅对应 N1。按来源编辑，已有活动项时新增只保存。交互输入订阅地址时正常回显，管道和 `--url-stdin` 保持不变。 |
| `override` | `override enable`、`override disable`、`override status`、`override ports all`、`override ports config`、`override log LEVEL` | 用 `enable/disable` 替换 `on/off`，新增状态查询。保留 WebUI 启用条件及 `log default` 恢复默认级别的语义。 |

### 服务状态与自动化

- `init` 保留 `--webui=true|false` 和无人值守初始化能力。日常用 `webui enable/disable` 控制功能可用性，`start/stop/restart` 只作用于 WebUI 和 worker 的当前运行状态。原顶层 `enable/disable` 的开机启动控制单列为 `webui autostart enable|disable`，避免与功能开关混淆。状态输出分别展示三项。
- 原 `health [--url]` 的就绪检查、退出码及管理地址输出由 `webui status --wait [--url]` 承接。普通状态查询无需等待。监听修改失败应恢复，修改或重置凭据后旧会话失效。
- 根、对象和操作三级均提供帮助。明确必选参数和互斥选项，校验失败不得执行操作。非交互模式缺少必要输入时明确报错，不等待终端。结果写标准输出，诊断写标准错误，统一并记录退出码。密码与订阅地址不进入命令行参数、帮助示例或诊断日志。
- 保留隐藏的 `serve`、`worker`、`boot`、`prepare-uninstall`、`apply-update`，核对 systemd、procd、软件包钩子和更新任务的调用。移除重复公开别名，发布说明列出破坏性变更及替代命令。同步修改仓库脚本、自动化测试、错误提示、README 和服务端指南。

## RC2-D4 安装脚本与职责收束

**P1，实施中。** [安装器](../shell/installer/main.sh)仅负责 Sing Man 安装和卸载。日常应用更新、内核运维、配置、WebUI 和凭据管理由 Go 后端负责。安装器不增加第二套内核下载或管理逻辑。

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
| 远程配置 | `subscription` | 服务商提供的完整 sing-box JSON 原文 | 重新下载完整配置，保留其 DNS、路由和面板设置 |
| 远程节点 | `nodes` | 有效节点与内置平台模板合成的完整 JSON | 重新提取节点并合成，使用内置面板选节点 |

选中「远程配置」时说明为「下载完整配置」，选中「远程节点」时说明为「仅导入节点」。新建、编辑、列表与 TUI 使用统一名称。两种远程来源的管理接口均返回完整 `address`，保留路径和查询参数。内部来源值和 CLI 参数保持不变。

## RC2-N2 共享节点转换器

参考 `sing-sub` 的 `worker/domain/subscription/converter.ts` 和 `outbound.ts`，三端共用一份 Go 实现。转换在 Sing Man 后端完成，无需外部转换服务。

- 两种订阅复用[共享下载组件](../internal/configuration/subscription.go)，仅连接公网 HTTPS，重定向逐跳校验，TLS 使用系统信任库。不提供私网订阅白名单或额外 CA。保留超时和大小限制。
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

按运行平台取模板并填入节点，检查所有出站、DNS 和规则集引用，再走 C1 的覆盖、内核校验与提交过程。仅保存生成的完整 JSON，不另存服务商的节点订阅响应。应用升级、重启和切换沿用已保存配置，直到下次成功更新订阅才采用新版模板。更新失败保留上次可用配置与节点列表。

## RC2-N5 订阅信息

[下载逻辑](../internal/configuration/subscription.go)仅对远程节点调用[转换器](../internal/configuration/nodes.go)。跳过数为候选条目数减去实际导入节点数。直连、选择器、依赖其他出站或无法解析的条目都可能计入。截图中的 37 表示导入节点数，8 表示未导入条目数，具体构成无法从截图判断。远程配置整份校验，失败则拒绝提交，不逐项过滤，也不显示跳过数。

保留节点转换统计，列表不显示跳过数，见[实施要求](#试用反馈实施范围)。两种订阅均可从响应头 `Subscription-Userinfo` 获取已用流量、总量和到期时间。缺失或无效的字段隐藏，不影响配置更新。仅在配置提交成功后刷新对应信息。

## RC2-C1 保存、切换与恢复

### 取消配置数量限制

**已确认。** Windows、Debian 和 OpenWrt 取消 32 份配置的固定上限。本地配置、远程配置和远程节点均不设单独或合计数量配额。

- 删除[新增配置](../internal/configuration/profile.go)和[读取索引](../internal/configuration/files.go)时的数量判断及对应错误。已有索引超过 32 份时正常读取，不截断、不清理、不迁移。
- 删除[错误映射](../ui/src/ui/host.ts)中的 `profile limit reached` 分支及[前端词条](../ui/src/ui/translations.ts)「配置数量已达上限」。各入口不按数量禁用新建或导入。
- 保留现有单文件 4 MiB 限制、索引完整性、ID 唯一性、路径安全和配置校验。

### 保存与切换规则

**原问题**　Windows 保存非活动订阅 `test` 后，停核切换时报 `initialize outbound[9]: domain resolver not found: local`。界面只管理活动配置，导致无法修复或删除 `test`。删除当前配置时自动选中首个剩余条目也可能触发同一错误。

试用前的 Windows 逻辑仅在活动配置或覆盖变化时校验。复用 [Linux 保存前校验](../internal/manager/profiles.go) 的规则，覆盖新增、导入、替换、修改订阅地址及手动和自动更新。

| 操作 | 目标行为 |
| --- | --- |
| 下载或导入 | 先在临时位置按目标覆盖和宿主规则生成候选配置，以当前内核校验。失败不新增条目、不覆盖原文。缺少内核时提示安装，禁止把未校验内容记为可用。 |
| 首份与后续新增 | 首份有效配置可设为当前配置，保持停核。已有当前配置时仅保存，切换由用户明确触发。 |
| 重命名 | 只改索引，断网可用，不下载、不重启、不改变更新时间。 |
| 更新或替换 | 按 ID 操作。非活动配置不影响运行；当前配置通过校验后按原运行状态应用。下载、写入或应用失败保留旧地址、原文、时间、活动 ID 和原运行状态。 |
| 切换与启动 | 停核和运行中均重新校验，失败保留原选择。内核升级、覆盖变化或外部修改导致失效时仍允许管理。 |
| 删除 | 非活动配置可独立删除。删除当前配置需先停核，删除后允许无活动配置，不自动选择其他条目。 |

## RC2-U1 配置管理与错误反馈

设置页和控制面板共用 `ConfigurationCard`、下拉选单及操作布局。选中即切换，无「使用」按钮。失败时保留实际活动 ID，展示生效名称，问题项可编辑、更新或删除。此时隐藏覆盖区，避免误改生效配置。

设置页与控制面板直接复用同一个 `ProfileActions`。远程来源依次显示更新、编辑、删除三个方形图标按钮，整组与上方「新建配置」等宽且右缘对齐。更新中和重试保持图标占位，提供工具提示及可访问名称。本地配置隐藏更新，其余按钮靠右。预览紧邻下拉框。UWP「编辑」、目录「打开」和「检查更新」复用 `SettingsAction`，清理图标与文字按钮使用共享紧凑间距。

共享 [配置操作组件](../ui/src/ui/ProfileConfiguration.tsx) 按目标 ID 打开，提交前确认目标仍存在。CLI、TUI、WebUI 与 Windows 对相同操作执行同一规则。时间与「更新」按钮分开显示。具体失败原因优先，状态说明与错误放在同一处，见[必要报错](#何时需要专门报错)。

## RC2-U2 只读预览

Windows GUI 和 WebUI 共用一个配置弹窗。顶部「编辑」「预览」切换时保留输入。下拉框旁的预览图标直接进入预览页。正文为只读 JSON，支持原生选取复制。沿用 Go `json.Indent`，保留键序、转义和数字精度。

- 本地配置预览当前输入。已保存的远程配置和远程节点在来源、地址未变时读取已保存文件，支持离线查看。
- 新建或变更远程来源、地址时，Windows `PreviewDraft` 与已认证 WebUI `POST /api/v1/configuration` 复用[下载与转换](../internal/configuration/preview.go)。远程节点套用宿主模板。预览不写原文、索引或运行配置，不切换内核。
- 后端仅在内存中暂存最近一份远程结果和元数据，最长五分钟。保存时核对来源、地址与摘要，失效后重新下载并比对，内容变化则要求重新预览。正式提交仍执行内核校验。手动更新始终重新下载。
- TUI 以只读分页展示已保存内容，Esc 或 q 退出。CLI 保持原文输出。

## RC2-U3 新建、编辑与退出

- 新建和编辑共用 N1 的三项下拉选单。来源说明沿用 N1。切换来源保留各自草稿。两种订阅均编辑名称与地址。GUI、WebUI 和 TUI 直接显示完整订阅链接，支持复制和编辑，无密码掩码或显隐按钮。本地配置支持导入、替换和编辑 JSON。WebUI 文件来自浏览器上传，禁止传入服务器任意路径。保存前说明更换来源的影响。
- 新建和编辑的提交按钮统一为「保存」。两种远程来源均要求名称和地址去除首尾空白后非空。无有效修改、读取或提交中禁用保存。只切换来源不能绕过必填检查。按钮和回车共用提交条件。空白新建表单仅切换来源不触发未保存提示，已填写的其他来源草稿仍受保护。
- 保留 HTTPS、JSON 和内核校验。下载、校验、保存期间防止重复提交，失败保留输入并定位错误。以宿主返回状态刷新界面，正常成功不再弹出通知。
- 所有带草稿的弹窗复用 `ProductDialog`。有改动时点遮罩或按 Esc 留在原处，标题内只提示一次「未保存」。取消和右上角关闭立即丢弃未提交的修改，无二次确认。提交期间禁用取消与关闭，失败后恢复。无修改可直接关闭。
- Windows 先确定关闭意图。最小化到托盘保留内存草稿，恢复窗口后继续编辑。标题栏、Alt+F4、托盘退出均覆盖。配置有改动时请求退出程序，在原弹窗提示未保存。WebUI 刷新和关页使用浏览器原生未保存提示。敏感草稿不写入浏览器持久存储。
- 复用 `ui/` 控件及 [界面规范](UI_DESIGN.md)，覆盖窄屏、放大文字、键盘操作、焦点恢复和中英文文案。

## RC2-P1 面板与服务

本地配置和远程配置保留已有面板。远程节点统一由宿主提供内置面板，通过 `proxy` 选择节点。模板不写死示例面板端口或密钥。Linux 仅在 WebUI 已启用且能通过现有认证代理安全访问时补齐面板。内核端监听回环地址，不新增对外裸露的管理端口。无法满足时显示原因，保持原配置。验证面板资源、偏好、下载失败重试和内核重启后的重连。

## RC2-A1 全仓代码与性能审计修复

**P0，已实施。** 2026-12-17 基于 `0.1.0-rc.2` 全仓代码完成四路并行审计（共享前端与 GUI/WebUI 宿主、CLI/TUI 与安装脚本、共享 Go 后端与安全、Windows GUI 与服务层）。下表按优先级汇总全部发现与最小修复方案，对应验收项见[全仓审计修复验收清单](RC_2_PROGRESS.md#全仓审计修复验收清单)。

### Must fix（明确 Bug / 规格违背 / 状态错误）

| 编号 | 位置 | 审计发现 | 建议修复方案 |
| --- | --- | --- | --- |
| A1 | [backend_windows.go](../cmd/gui/backend_windows.go) | `b.autostart` 仅在 `saveSettings` 写入，未在启动时从注册表初始化，重启后「开机自启」永远显示关闭。 | 在 `newBackend` 补 `b.autostart.Store(autostartEnabled())`。 |
| A2 | [settings.go](../internal/manager/settings.go) | `settings.json` 中 `cfg.Linux == nil` 时，`saveState` 静默忽略 `StartupDelay`，重启后延迟自启失效。 | 脏判断包含 `cfg.Linux == nil && s.Delayed`，写盘前初始化 `cfg.Linux`。 |
| A3 | [tui_pages.go](../cmd/cli/tui_pages.go) | `readTUISnapshot` 每 1–5 秒获取全局排他锁 `manager.Lock()` 仅用于读原子文件 `settings.json`，易致并发 WebUI/CLI 报 `device busy` 且遇锁跳过偏好读取。 | 移除 `readTUISnapshot` 中的 `manager.Lock()`，直接调用 `readPreferences()`。 |
| A4 | [tui.go](../cmd/cli/tui.go)、[tui_layout.go](../cmd/cli/tui_layout.go) | 定时快照每 5 秒无条件触发 `\x1b[H\x1b[2J` 全屏清屏，破坏配置只读预览的鼠标拖选并引起 SSH 闪烁。 | 对比快照或渲染帧差异，无变化时跳过重绘（预览态暂停无变化周期清屏）。 |
| A5 | [ServiceShell.tsx](../ui/src/ui/ServiceShell.tsx)、[ApplicationLogs.tsx](../ui/src/ui/ApplicationLogs.tsx) | 日志在 `<pre>` 内滚动，切走再切回日志页签时 `<ApplicationLogs>` 重新挂载并跳回底部，违背「保留旧日志滚动位置」规范。 | 将 `<pre>` 的 `scrollTop` 与 `follow` 提升到外层持久化，在 `useLayoutEffect` 恢复。 |
| A6 | [ProductDialog.tsx](../ui/src/ui/ProductDialog.tsx)、[ProfileConfiguration.tsx](../ui/src/ui/ProfileConfiguration.tsx)、[LoopbackSettings.tsx](../ui/src/ui/LoopbackSettings.tsx) | 编辑脏表单保存期间「取消」和右上角「×」仍可点击，关闭弹窗但后台写入继续且吞掉错误。 | 三处关闭/取消按钮统一改为 `disabled={busy}` / `disabled={saving}`。 |
| A7 | [ProfileConfiguration.tsx](../ui/src/ui/ProfileConfiguration.tsx) | 配置预览直接把 `previewDraft()` 返回的 `draft.error` 传给 `t()`，原始后端诊断文案会直接暴露给用户。 | 经 `profileFailure(value.error) ?? 'Could not read configuration'` 映射后再存入 `draft`。 |
| A8 | [ProfileConfiguration.tsx](../ui/src/ui/ProfileConfiguration.tsx) | 在配置「预览」页点「保存」触发校验失败时，本地 JSON 与地址分支未切回编辑页，且同步 `.focus()` 对隐藏输入无效。 | 三个校验分支均调用 `setPreview(false)` 并通过 `requestAnimationFrame` 聚焦目标输入框。 |
| A9 | [ServiceShell.tsx](../ui/src/ui/ServiceShell.tsx) | 点「返回主页」卸载按钮并施加 `inert` 导致焦点落回 `document.body`；进入设置页聚焦 `tabpanel` 而非目标标题。 | 进入设置时记录触发按钮并在返回时恢复焦点；进入设置页聚焦内容区首个标题（`tabIndex={-1}`）。 |
| A10 | [ServiceHostWindow.tsx](../ui/src/ui/ServiceHostWindow.tsx) | `overrides` 渲染守卫漏判 `snapshot.ipv6Override !== undefined`，其余覆盖项缺省时 IPv6 开关被静默隐藏。 | 在 `ServiceHostWindow.tsx` 覆盖区守卫条件补上 `\|\| snapshot.ipv6Override !== undefined`。 |

### Should fix（UI 规范缺口 / 性能瓶颈 / 竞态 / 缺失测试）

| 编号 | 位置 | 审计发现 | 建议修复方案 |
| --- | --- | --- | --- |
| A11 | [ProfileConfiguration.tsx](../ui/src/ui/ProfileConfiguration.tsx)、[ProductDialog.tsx](../ui/src/ui/ProductDialog.tsx)、[ServiceShell.tsx](../ui/src/ui/ServiceShell.tsx)、[service-shell.css](../ui/src/ui/service-shell.css)、[ServiceHostWindow.tsx](../ui/src/ui/ServiceHostWindow.tsx)、[UpdateAction.tsx](../ui/src/ui/UpdateAction.tsx)、[ApplicationLogs.tsx](../ui/src/ui/ApplicationLogs.tsx) | ① `ProfileActions` 缺少窄空间「更多配置操作」溢出菜单；② 3 处关闭图标绕过共享 `IconButton` 缺提示且默认英文 `'Close'`；③ 模式滑块换行后仍限宽 `232px` 未铺满卡片；④ 「退出登录」未用 `SettingsAction`、更新按钮错误/成功态宽度跳变、日志/面板同级按钮不等宽；⑤ 控制面板键盘回退聚焦跳过端口开关；⑥ 清理目录失败仍关闭弹窗。 | ① 补齐溢出菜单（按删除→编辑折叠）；② 统一换用 `IconButton` 且默认值走 `t('Close')`；③ `@container` 换行时铺满卡片；④ 统一 `SettingsAction` 与等宽按钮组；⑤ 回退选择器加入 `.service-port-row input:enabled`；⑥ 仅 `await execute(...)` 成功时关闭目录弹窗。 |
| A12 | [manager.go](../internal/manager/manager.go)、[override_cache.go](../internal/manager/override_cache.go)、[dashboard.go](../internal/manager/dashboard.go) | 每次 `GET /snapshot` 轮询读并解析 `settings.json` 6 次、读 4MB `config.json` 2 次、算 4MB SHA-256 2 次、跑 ANSI 正则 2 次（且 `logColor` 与 `diagnostic.go` 重复）、每次新建 `http.Transport`。 | 在 `snapshot()` 顶部读一次设置与配置向下传递；复用已算摘要、`configuration.PublicLog` 与长生命周期 `http.Client`。 |
| A13 | [dashboard.go](../internal/manager/dashboard.go) | `panelTargetCache.get` 持 `c.mu` 执行最长 35s 的 `systemctl`/`ubus` 与 `/proc` 扫描，阻塞并发代理请求；`ErrorHandler` 对常规 `context.Canceled` 也清空缓存。 | `resolve(ctx)` 期间释放 `c.mu`；`ErrorHandler` 忽略 `context.Canceled`。 |
| A14 | [update_windows.go](../cmd/gui/update_windows.go)、[core_windows.go](../cmd/gui/core_windows.go)、[backend_windows.go](../cmd/gui/backend_windows.go) | ① 核心更新只比对 `PID` 未比对 `Created`，PID 复用时跳过 `adoptCore`；② 仅 `startCore` 处理了服务 12s 空闲退出重连，其余 5 处空闲安全 IPC 遇边界报 `unexpected EOF`。 | 补全 `Created` 比对；仅空闲断连且请求未进入上传阶段时允许一次重连，重启及业务错误不重放。 `validateConfig`、`cleanDirectory`、`retry`、`InstallCore`、`removeCore` 共用一次重连逻辑（上传重试前 `Seek(0, io.SeekStart)`）。 |
| A15 | [install_windows.go](../internal/winservice/install_windows.go)、[webview_windows.go](../cmd/winservice/webview_windows.go)、[installer.nsi](../cmd/gui/installer.nsi) | ① `recoverCore` 直接 `os.RemoveAll` 未用 `retryCoreFile`，遇短暂文件锁会中断回滚；② 中断的 WebView2 引导在 `$INSTDIR` 残留 `webview-*`，导致卸载非递归 `RMDir` 永久失败。 | `recoverCore` 复用 `retryCoreFile`；将 `webview-*` 移至 `%ProgramData%\Sing Man\` 或在安装与卸载阶段清理残留。 |
| A16 | [nodes.go](../internal/configuration/nodes.go) | 节点解析器将合法 VMess 的 `"aid": ""` 判错丢弃，并将原生 JSON 中 `>= 1e6` 的整数经 `fmt.Sprint` 转科学计数法后静默跳过。 | 空 `alterId` 跳过解析；`validNodeValue` 按数值类型分支校验。 |
| A17 | [initialize.go](../cmd/cli/initialize.go)、[config.go](../cmd/cli/config.go)、[tui_terminal.go](../cmd/cli/tui_terminal.go)、[main.sh](../shell/installer/main.sh)、[tui_pages.go](../cmd/cli/tui_pages.go) | ① `init --webui=false --bind` 未校验即持久化；② CLI 和 TUI 将订阅地址按密码隐藏；③ TUI 快速按 `Esc`+`Ctrl+C` 吞中断；④ 安装脚本在 stdout 重定向或 `TERM=dumb` 时跳过 `sing-man init`；⑤ TUI 流量格式化器在 `>= 1 EiB` 丢行。 | ① 保存前调用 `SetListener` 校验；② CLI 正常回显订阅地址，TUI 新建、切换来源和编辑均按普通 URL 显示，字段标签按来源决定，仅密码输入隐藏；③ `switch d.buffer[1]` 补 `case 3`；④ 安装脚本改判 `[ -t 0 ] && [ -t 1 ] && [ "${TERM:-}" != dumb ]`；⑤ 流量循环保留最大单位输出。 |
| A18 | [dashboard_windows.go](../cmd/gui/dashboard_windows.go) | `watchDashboard` 在 `DownloadFailed` 终态后未清零 `delay`，仍继续轮询 IPC 与 TCP 表长达 2 分钟。 | `download == dashboard.DownloadFailed` 时置 `delay = 0`，挂起等待重试唤醒。 |
| A19 | [store.go](../internal/store/store.go)、[socket.go](../internal/server/socket.go)、[webview_windows.go](../cmd/winservice/webview_windows.go)、[app_update_windows.go](../cmd/winservice/app_update_windows.go) | 高风险持久化、权限与安装升级路径缺少单测（且 `WriteOwned` 将负数 `group` 强转 `uint32` 并硬编码 `Uid: 0`）。 | 补齐原子存储、负 `group` 校验、`SO_PEERCRED`、WebView2/应用更新单测及 `b.autostart` 启动回读测试。 |
| A20 | [ProductDialog.tsx](../ui/src/ui/ProductDialog.tsx)、[styles.css](../ui/src/styles.css) | 弹窗「未保存」提示因 `.product-dialog-title-text` 为块级 `-webkit-box` 被挤到第二行，叠加 `margin-inline-start` 产生 8px 错位缩进并撑高标题栏致右侧 `×` 悬空，且三级灰字反馈过弱。 | 将 `.product-dialog-title` 改为横向 `flex`（`align-items: center; gap: var(--ui-gap); flex-wrap: wrap`），去掉 `margin-inline-start` 让「未保存」与标题同行紧邻，并改用 Fluent 2 警告色轻量胶囊样式。 |
| A21 | [profile-configuration.css](../ui/src/ui/profile-configuration.css) | 配置预览 `.config-code` 使用 `block-size: clamp(10rem, 100dvh - 15rem, 32rem)`，在 `1040×720` 默认窗口下占满约 97% 视口高度，切页跳动剧烈且在缩放/报错时易触发双滚动条。 | 改为 `block-size: clamp(12rem, 50dvh, 24rem); flex: 1 1 auto; max-block-size: 100%`，收敛弹窗高度并消除外层与内层双滚动条。 |

### Nice to have（代码共用 / 清理 / 微优化）

- **A22 前端共享与清理**：将 [cmd/cli/frontend/src/main.tsx](../cmd/cli/frontend/src/main.tsx) 未登录卡片拆子组件以释放重复的系统语言/深色监听并拦截已重置态的事件；[sign-in.css](../cmd/cli/frontend/src/sign-in.css) 复用 `motion.ts`；[profile-configuration.css](../ui/src/ui/profile-configuration.css) 为 `.config-code` 与 `.directory-path` 补 `-webkit-user-select: text`；修复或移除 [ServiceShell.tsx](../ui/src/ui/ServiceShell.tsx) 失效的 `memo(ConfigPortOverride)`；清理 [styles.css](../ui/src/styles.css) 死规则及 [translations.ts](../ui/src/ui/translations.ts) 中无引用的键（审计估计 59 个，实际核对清理 65 个）。
- **A23 后端与 CLI 清理**：[tui_pages.go](../cmd/cli/tui_pages.go) 复用 [main.go](../cmd/cli/main.go) 参数化后的 WebUI 凭据/监听修改函数；[nodes.go](../internal/configuration/nodes.go) 将 `rebuildNode` 允许字段表提到包级；[subscription.go](../internal/configuration/subscription.go) `PublicDialer` 交错拨号 IPv4/IPv6 避免 AAAA 耗尽 8s 预算；[storage_windows.go](../cmd/gui/storage_windows.go) 仅在字段非空时覆盖 `CloseAction`/`AutoConnect` 默认值；统一 [main.go](../cmd/cli/main.go) 的 `FlagSet` 错误输出与 root 校验，并在 TUI 后台 goroutine 补 panic 恢复保护终端状态。
- **已知取舍说明**：`internal/corefetch` 默认经 `gh-proxy.org` 同路径获取 Release 元数据（含 SHA-256）与安装包，属于 [下载加速](DEVELOPMENT.md#alpha-8-下载加速) 与 [无限期暂缓](DEVELOPMENT.md#无限期暂缓) 中已记录的架构取舍，不计入本次缺陷。

## RC2-T1 TUI 布局与控件对齐优化

**P1，已实施。** 在保持现有零外部 TUI 框架、80×24 SSH 兼容与 Catppuccin 主题的基础上，使 [cmd/cli/tui*.go](../cmd/cli/tui.go) 的信息分组、控件语义与交互习惯尽可能对齐 [前端设计规范](UI_DESIGN.md)。实施时同步补齐 [共享词库](../ui/management.zh-Hans.json) 并更新 [终端测试](../cmd/cli/main_test.go)。

| 编号 | 阶段 | 位置 | 优化目标与方案 |
| --- | --- | --- | --- |
| T1 | 高收益对齐 | [tui_pages.go](../cmd/cli/tui_pages.go)、[tui_modal.go](../cmd/cli/tui_modal.go) | 收束「配置」页布局：将 3 个分散新建按钮合并为单一「新建配置」，弹窗首行用来源选择器切换「本地配置 / 远程配置 / 远程节点」；方向键只移动焦点，Enter 或点击档案即切换，不设「设为当前」。等宽动作组保留预览、更新、编辑、删除，本地配置隐藏更新；元信息压缩为 1–2 行紧凑摘要。 |
| T2 | 高收益对齐 | [tui_pages.go](../cmd/cli/tui_pages.go) | 区分开关与只读状态点：开关开启态改用主题强调色 `tuiAccent`（而非状态绿 `tuiPositive`），采用带轨道感的样式（如 `[●━] 开` / `[━○] 关`），避免与顶栏 `● 运行中` 混淆。 |
| T3 | 高收益对齐 | [tui_layout.go](../cmd/cli/tui_layout.go)、[tui.go](../cmd/cli/tui.go) | 增强焦点与选择器交互：聚焦按钮由仅下划线改为反显/强调底色（TrueColor 强调底+深字，降级 16 色 `\x1b[7m`）；`selectValue` 除 `←/→` 外同步支持 `Enter`/`Space` 步进切换。 |
| T4 | 高收益对齐 | [tui_pages.go](../cmd/cli/tui_pages.go) | 对齐目录入口规范：工作目录归内核卡片、数据目录归应用卡片，内核运行中将清理按钮置灰禁用而非整行隐藏，停核后可点击确认。 |
| T5 | 高收益对齐 | [tui_pages.go](../cmd/cli/tui_pages.go) | 消除「配置覆盖」卡片内重复标题行：将总开关整合到卡片标题行右侧或简化行标签，关闭时收起下方子项。 |
| T6 | 结构与交互 | [tui.go](../cmd/cli/tui.go)、[tui_pages.go](../cmd/cli/tui_pages.go) | 对齐页签与卡片分组：保留首次进入打开内核页与独立 WebUI 页，`System` 改名为与 GUI 一致的「应用设置（Application）」，将「日志」提升为独立页签并保留滚动位置；内核页拆分为「服务状态」「启动」「内核」三张清晰卡片。 |
| T7 | 结构与交互 | [tui_pages.go](../cmd/cli/tui_pages.go) | 版本行紧凑化（对齐 `VersionRow`）：按状态展示单一主动作（检查更新 / 更新到目标版 / 下载内核 / 同位进度条），避免未查更时并列两个更新按钮。 |
| T8 | 结构与交互 | [tui_modal.go](../cmd/cli/tui_modal.go) | 弹窗细节对齐 GUI：确认弹窗保留默认聚焦「取消」，右侧按钮改用具体动词（删除 / 卸载 / 清理 / 重置）；表单有未保存修改时首次按 `Esc` 提示「未保存，再按一次 Esc 放弃」。 |
| T9 | 结构与交互 | [tui.go](../cmd/cli/tui.go)、[tui_layout.go](../cmd/cli/tui_layout.go) | 非弹窗态支持全局服务快捷控制（s 启停、r 重启），模拟 GUI 顶栏常驻操作；普通开关切换保持静默更新控件状态，仅异步任务/进度/错误占用底部状态栏。 |
| T10 | 可选进阶 | [tui_layout.go](../cmd/cli/tui_layout.go) | 宽屏终端（`>= 108` 列）在配置页启用「左档案列表 + 右详情/操作与配置覆盖」双栏布局，`< 108` 列自动回落最大 84 列单栏。 |

### OpenWrt 重装与重启复测

在 OpenWrt 25.12.6 模拟 worker 延迟退出四秒。原实现发出停止命令后立即启动，`procd` 仍返回正在退出的 PID，导致跳过启动。改为在重启路径等待 WebUI 与 worker 的 PID 均消失，最长十秒，遵守调用方取消信号。启动后仍核对 WebUI 与 worker 版本和健康状态。单独停止和 Debian 的 systemd 流程保持原样。

## RC2-A2 依赖与性能复核

2026-12-17 已实施。基准、测试范围和未完成的实机检查见[验收台账](RC_2_PROGRESS.md#依赖与性能复核清单)。

### 依赖与工具链

| 范围 | 升级结果 |
| --- | --- |
| 构建 | Go 1.26.12 → 1.27.5，CI Node.js 24.22.3 → 26.15.0 LTS，pnpm 11.25.0 → 12.29.0，TypeScript 5.9.3 → 7.0.2。三个前端包保持严格类型检查。 |
| 前端 | marked 18.0.5 → 18.4.2、@types/react 19.3.0 → 19.3.4、Vite 8.3.3 → 8.4.4。按上游约束更新 @babel/runtime、@rolldown/pluginutils、tabster，去掉重复的图标包。CI 测试使用 playwright-core 1.66.0。 |
| Go 模块 | go.mod 的 5 个直接、5 个间接模块均已是当前模块路径最新稳定版。补齐 yaml.v3 引用的 gopkg.in/check.v1 两条校验值。完整模块图中上游工具的依赖由所属模块管理，未将其全部引入本项目。 |
| 其他 | 核对 [GitHub Actions](../.github/workflows/ci.yml) 固定提交和 OpenWrt SDK 25.12.6，保持当前稳定版本。内核版本仍由现有下载策略决定。 |

### 性能与体积

- Windows 启动仍读取档案以检测外部变更，仅活动配置常驻原文。非活动配置保留内存摘要，选中、编辑和检查时读取目标文件，切换前验证摘要。提交直接定位本次操作的档案，保留失败回滚。索引格式不变。
- [配置能力检测](../internal/configuration/profile.go) 共享顶层 JSON 与入站解析，端口和日志检查复用覆盖规则，判断可用性时跳过整份输出编码。[档案读取](../internal/configuration/files.go) 复查文件身份、权限、大小，按文件大小多读一个字节检测变化，保留 4 MiB 上限。
- [Linux 快照](../internal/manager/manager.go) 用预分配的结构体切片输出日志，保留脱敏、空行过滤、顺序和 JSON 字段，不改变轮询间隔。
- 两端仅在打包时预压缩 JS、CSS。Windows ICO 的 256 像素图层改用无损 PNG，保留其余尺寸及 SVG 原稿。NSIS 固实压缩采用 16 MiB 字典，实测增至 32 MiB 仅再减少 141 字节。Debian 试用 xz 极限压缩未进一步缩小包，OpenWrt SDK 不接受 zstd:19，两端保留原生打包格式。

## RC2-R1 发行与更新

- [发布工作流](../.github/workflows/release.yml) 由推送到 `main` 触发。当前 `VERSION` 已改为 `0.1.0-rc.2`，开发期间保留在 `dev`。合入前确认版本为 `0.1.0-rc.2`，避免重新发布已撤回版本。
- 核查 GitHub 最新正式版、预发行发现、安装脚本和 `release-metadata` 分支残留。确认撤回包不会再被选中，稳定渠道无正式版时给出明确提示，预览渠道按预期识别 RC 2。
- 以全新安装为验收起点，验证当前版本的重装、升级、验签和失败回滚。
- 按[发布规范](DEVELOPMENT.md#发布)验收安装与更新。使用可编辑预发行，公开附件仅含三平台安装包。签名清单与索引通过仓库或 CI 交付。
