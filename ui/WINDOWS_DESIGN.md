# Windows 界面设计与优化

以 Windows 的 WinUI 3 设计和无障碍指南为准，通过 Fluent UI React v9 落地。共享布局和控件在 `ui/` 维护，宿主提供功能和数据。以下方案基于 `3.0.1-test.3` 的两张评审截图和源码，包含追加的旧版模式滑块与右上角控件设计。 [WinUI 3](https://learn.microsoft.com/en-us/windows/apps/winui) · [Fluent UI React v9 主题](https://github.com/microsoft/fluentui/blob/master/apps/public-docsite-v9/src/Concepts/Theming.mdx)

## 两处截图的调整

| 区域 | 截图与源码 | 拟调整 |
| --- | --- | --- |
| 设置页 · 配置卡片 | 「预览」纯文字，「管理配置」图标加文字，均使用小号按钮。通用设置行把短配置名与按钮组推到两端，间距随卡片拉宽 | 标题用「当前配置」，下行放配置名和一组同规格的文字操作「预览」「管理配置」。卡片跟随统一的设置内容列，操作同高、对齐，窄屏在配置名下换行。无当前配置时保留管理入口，说明预览不可用的原因 |
| 快捷控制 · 标题行 | 「打开设置」使用小号文字按钮，右侧另有关闭图标。宽窗也使用模态 `Dialog`，截图中的设置入口处于焦点状态 | 改为「服务控制」左对齐、「设置」右对齐，使用标准尺寸和次要层级。宽窗由齿轮锚定非模态 `Popover`，点外部、再点齿轮或按 Esc 收起，标题行省去 ×。窄屏保留底部上滑及右上角 ×，面板内滚动，两种布局共用卡片和操作 |

设置页页签的强调线表示选中，外框表示键盘焦点。两者都需清晰。实测分别用鼠标和键盘打开，确认焦点放置符合预期，排查截图中返回入口的左缘。宽窗浮层从键盘打开时，将焦点放到第一个可用的配置控件，无可用配置控件时使用后续可用操作。关闭时从键盘路径回到齿轮，通过鼠标点外部关闭时让外部目标正常接收焦点，进入设置时直接聚焦目标页标题或编辑区。窄屏按模态规则管理焦点。宽窗使用可轻触关闭的浮层、窄屏使用底部模态面板，是 Sing Man 的响应式设计。 [按钮](https://learn.microsoft.com/en-us/windows/apps/develop/ui/controls/buttons) · [对话框与浮层](https://learn.microsoft.com/en-us/windows/apps/develop/ui/controls/dialogs-and-flyouts/) · [键盘交互](https://learn.microsoft.com/en-us/windows/apps/develop/input/keyboard-interactions)

## 全界面优化范围

`3.0.1-test.3` 的共享与桌面样式分别定义了设置卡片内距和设置行间隔。模式选择通过 Fluent 内部类隐藏单选指示。入站编辑器打开第二个模态确认重置，快捷控制与全局 Toast 同时消费同一个错误。

| 区域 | 拟调整及检查 |
| --- | --- |
| 顶栏、窗体 | 默认 1040×720 宽窗。启停、重启与齿轮归为服务控制组。系统组依次放最小化、最大化或还原、关闭，按钮占满标题栏高度，显示窗口活跃状态，关闭使用 Windows 的危险操作颜色。缩窄后优先保留按钮命中区，品牌可截断，状态文字保留可访问名称。实测时核对拖拽区、系统菜单、双击和最大化或还原行为 |
| 快捷控制 | 配置卡片上行左侧标题、右侧预览与编辑图标入口，下行配置选择和「更新」。最近成功时间放在就近的次要文字位置。模式卡片上行左侧「代理所有端口」、右侧开关，下行左侧「模式」、右侧分段滑块。当前配置支持端口覆盖时显示上行。停机时仍可打开设置 |
| 统一设置页 | 保留「配置」「日志」「应用设置」。返回入口与分页分组，在窄窗按整组重排。配置预览、列表管理与编辑在配置分页内打开，离开未保存内容时在原页确认，取消后保留草稿与编辑位置。配置覆盖的入站设置与「代理所有端口」用同一套设置行及状态反馈，能力由宿主提供 |
| 日志、应用设置 | 日志使用页面命令区和可滚动内容区，确认「复制」「清空」层级及空态，用户浏览旧日志时保持位置。关于、语言、主题、下载代理、更新、启动、UWP 和高级设置共用标题、设置卡片和字段对齐。下载按钮保持动作名称，检查中、已是最新版、失败和下载进度就近显示 |
| 对话框与提示 | 审核入站和代理地址编辑、主题色、UWP、更新说明、退出、提权及权限交接。需要用户确认的任务用共享对话框。入站重置改为编辑器内联确认，取消后保留内容。服务控制退场后再进入提权确认。就地说明可恢复的失败，用共享消息条显示持续状态，同一事件只在一个位置提示 |
| 官方 Dashboard 边界 | 审核容器尺寸、加载和不可用状态、重试、外部打开，以及进出 iframe 的键盘焦点和返回设置后的面板位置恢复。宽窗实测点击 iframe 时浮层能否关闭，键盘可正常回到外壳。官方面板内部由上游维护 |

源码入口可从共享外壳、Windows 主窗口及桌面设置定位。 [共享外壳](src/ui/ServiceShell.tsx) · [浮层样式](src/ui/service-shell.css) · [标题栏](src/ui/WindowTitleBar.tsx) · [Windows 主窗口](../desktop/frontend/src/App.tsx) · [当前配置](../desktop/frontend/src/components/DesktopConfiguration.tsx) · [桌面设置与编辑器](../desktop/frontend/src/components/SettingsPage.tsx) · [Windows 样式](../desktop/frontend/src/index.css) · [共享样式](src/styles.css)

### 模式切换滑块

- **复刻旧版外观。** 「代理 / TUN / 混合」（`Proxy / TUN / Mixed`）等宽横排，共用圆角底槽。单个内嵌滑块以描边、轻阴影和高对比文字标记选中项，在三段间按旧版 `250ms cubic-bezier(.55, .55, 0, 1)` 平移。宽窗浮层和窄屏底部面板共用这一布局。窄屏增加触控热区，增大文本时允许标签在段内换行。 [共享滑块样式](src/ui/service-shell.css)
- **保留单选交互。** 点击、触摸或方向键选择，讲述人可读出组名和选中项。底层继续用 Fluent `RadioGroup` 与公开 slot，滑块负责视觉选中，键盘焦点框独立显示。减少动态效果时直接定位，对比度主题下使用系统颜色区分选中和焦点。
- **位置由宿主状态决定。** 切换处理中保留当前选中项并避免重复提交，宿主确认后滑向新选项。配置卡片及端口行保留原有显示，通过操作锁防止并行提交。失败或取消提权时按宿主返回的模式显示。若提权使浮层收起，确认流程结束后恢复到齿轮。
- **端口开关。** 「代理所有端口」说明开启后的行为。关闭时按当前配置的端口规则运行。快捷控制与配置覆盖共用状态，针对当前配置判断支持情况。写入期间保留开关的确认状态、键盘焦点和面板实例。

窄屏面板从底部上滑进入（250 ms），向下退回屏幕底部（167 ms）。退出配合淡出，完成后恢复焦点。减少动态效果时直接切换。 [Windows 动效](https://learn.microsoft.com/en-us/windows/apps/design/motion/)

## 实现规范

以下规则适用于 Windows 界面及相应的共享组件。具体页面改动按审阅结论实施。

1. **组件与层级。** 先用 Fluent v9 公开组件、尺寸、外观、slot 和主题令牌。二元且即时生效的设置用 Switch，互斥模式用 RadioGroup，从较长列表中选一项用 Dropdown，多项勾选用 Checkbox，分页用 TabList。提交或当前任务最主要的动作可使用强调样式，同一操作组最多一个强调操作。同组常规操作用同一尺寸和视觉层级。可用地址访问的页面用链接语义，返回用统一的返回控件，图标按钮提供本地化名称和 Tooltip。窗口按钮按 Windows 标题栏规范使用独立的尺寸和状态。 [应用设置](https://learn.microsoft.com/en-us/windows/apps/design/app-settings/guidelines-for-app-settings) · [标题栏](https://learn.microsoft.com/en-us/windows/apps/design/basics/titlebar-design) · [按钮](https://learn.microsoft.com/en-us/windows/apps/develop/ui/controls/buttons)
2. **间距与排版。** 共享页面、卡片和控件组使用同一套间距、字体和语义颜色令牌。Windows 使用 Segoe UI Variable 与适当的系统字体回退。标题、说明、字段和状态按语义使用一致的字号和字重。以同组控件 8、内容分组 12、卡片内缘 16 CSS px 作为项目布局起点，具体沿用组件令牌。窄窗先调整列和换行，再调整密度。触屏快捷面板的目标采用项目基线 44×44 CSS px，同组目标之间至少 4 CSS px。通过公开 slot 或自有布局元素控制尺寸和溢出，避免依赖 Fluent 生成的内部类名和桌面全局覆盖。 [间距](https://learn.microsoft.com/en-us/windows/apps/design/basics/content-basics) · [排版](https://learn.microsoft.com/en-us/windows/apps/design/signature-experiences/typography) · [触控](https://learn.microsoft.com/en-us/windows/uwp/input-and-devices/touch-interactions)
3. **焦点与模态。** DOM 焦点顺序与视觉阅读顺序一致。Tab/Shift+Tab、方向键、Enter/Space、Esc 行为按组件语义验收，始终保留可辨识的键盘焦点。模态只保留一个活动面板，打开时聚焦任务内容或安全操作，关闭时回到触发控件或当前页面的合理位置。破坏性确认使用具体动词，初始焦点放在安全操作上。对话框标题、内容、操作顺序和短窗滚动由共享布局控制。 [对话框与浮层](https://learn.microsoft.com/en-us/windows/apps/develop/ui/controls/dialogs-and-flyouts/) · [键盘交互](https://learn.microsoft.com/en-us/windows/apps/develop/input/keyboard-interactions)
4. **主题与状态。** 共享层统一背景、描边、圆角、阴影及默认、悬停、按下、选中、禁用、焦点状态。选中、错误和运行状态应有文字、图标或形状线索，并支持系统对比度主题。加载、处理中、成功、失败分开表达，进度和错误就近展示并提供必要的读屏播报。材质沿用现有原生主题约定。动效遵从系统减少动态效果偏好。 [对比度主题](https://learn.microsoft.com/en-us/windows/apps/design/accessibility/high-contrast-themes) · [InfoBar](https://learn.microsoft.com/en-us/windows/apps/develop/ui/controls/infobar) · [现有材质约定](FRONTEND_HOST.md#windows-mica)
5. **文案与溢出。** 中英文统一用短动作词和一致的术语。保留任务所需的错误原因、风险和下一步，省去重复说明。图标和可见标签提供可读的名称。用真实长配置名、路径、URL 和英文文案验证换行。确需截断时，在可操作位置提供完整值，关键操作和反馈保持可见，代码与日志在自身容器滚动。 [可访问文本](https://learn.microsoft.com/en-us/windows/apps/design/accessibility/accessible-text-requirements) · [语言契约](../DEVELOPMENT_PLAN.md#统一界面与官方面板)

## 实施与合并验收

1. 先统一共享标题栏、表面、设置卡片、按钮组和焦点规则，处理两张截图的场景，移除对应的重复样式。
2. 将规则应用到配置、日志、应用设置和各对话框，逐条核对正常、空、处理中、失败和权限恢复路径。
3. 用生产构建核对下表，记录版本、窗口尺寸、系统缩放、语言、主题、输入设备和结果。共享界面变更须通过桌面前端和 WebUI 构建与界面回归，Windows 专有交互须在实际 Windows 窗口或 WebView2 验证。截图和自动化测试可作为证据，实际焦点与系统行为另行记录。规范项未通过时修复后复验，复验通过后合并。

| 场景 | 通过标准 |
| --- | --- |
| 视口与缩放 | 1040×720 默认宽窗、400×480 窄窗、320×350 最小短窗，另测切换断点两侧与打开浮层时调整大小。没有裁切、意外横向滚动或遮挡，短窗动作仍可达。Windows 实测 100%、125%、150% 显示缩放及增大文本，浏览器测试单独记录 |
| 键盘、触屏、讲述人 | 覆盖齿轮、页签、模式、返回、关闭、iframe 边界和所有确认/取消路径，核对 Esc、焦点恢复、讲述人的名称与状态，以及窄屏触控目标和外部关闭行为。宽窄均检查滑块三段定位、双向切换、失败或提权取消、对比度主题和减少动态效果 |
| 主题和语言 | 浅色、深色、系统对比度主题和减少动态效果。验证中英跟随与手动切换、长值及缺数据。主题相关改动按现有材质验收项复测 |
| 工作流 | 覆盖停机、运行、启停重启、无配置、预览、管理、编辑取消、日志、提权、下载失败和 Dashboard 失联。状态、进度与错误清晰，每次只出现对应的提示或模态 |
