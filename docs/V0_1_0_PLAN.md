# 0.1.0 正式版开发方案

基线 `0.1.0-rc.1`，目标 `0.1.0`。2026-12-15 启动开发，面向正式发行渠道交付。[验收台账](V0_1_0_PROGRESS.md) · [开发规范](DEVELOPMENT.md) · [RC 1 结项台账](https://github.com/Leovikii/sing-man/blob/4355e2dc413a6c73b31136bf1e2a7ff913509c6d/docs/RC_1_PROGRESS.md)

本版共 18 项任务，按功能分组。修复前记录对应 [dev 基线](https://github.com/Leovikii/sing-man/tree/ffd4a1a)，当前版本的验证结果及剩余风险见[候选包验证](V0_1_0_PROGRESS.md#2026-12-15-候选包验证)。优先完成智能连接和控制面板的实机复核，并修复 A01–A04。发布前复检 D1、D2 安全补丁。性能和依赖评估项需记录实测结果及采用或暂缓的理由。各项进度和证据见[验收台账](V0_1_0_PROGRESS.md)。

## 启动与网络恢复

### V010-W1 Windows 智能自动连接探测修复与优化

- **已复现问题**　RC 1 在 `smart`（智能自动连接）模式下使用 `https://clients3.google.com/generate_204` 判断当前网络是否可直接访问海外。2026-12-15 在中国电信双栈物理网卡（绕过 `tun0` 绑定物理源 IP）实测结果如下。
  - 国内 DNS（AliDNS）未污染 `clients3.google.com`（返回真实 A/AAAA 记录），而 `www.google.com` 正常污染。
  - 物理网卡 IPv4 直连 `https://clients3.google.com/generate_204` 超时，但 **IPv6 直连返回 `HTTP/1.1 204 No Content`**；同网卡 IPv6 直连 `https://www.google.com/generate_204` 超时（经代理返回 `204`）。
  - Go 默认 `http.Transport` 启用双栈 Happy Eyeballs，并发建连后经 IPv6 收到 `204`，触发 `connectionRound` 立刻返回 `"standby"`，导致程序在受限网络下误入「智能待机」而不启动内核。
- **方案选型**　继续采用 **HTTPS `204` 端到端探针**。相比纯 DNS（DoH/干净 DNS 下误判）、ICMP/纯 TCP（无法识别 SNI 阻断与门户劫持）或 GeoIP 接口（旁路由分流下易与实际直连能力不一致），HTTPS `204` 兼具零响应体、TLS 证书防伪造和真实端到端可达性校验。
- **改动范围**
  1. **更换海外探针**。用 `https://www.google.com/generate_204` 替代 `clients3`，继续验证 TLS 证书并禁止跳转。成功仅代表该目标经当前网络可达。保留双栈，不用 DNS 结果或 IP 归属直接决定待机。
  2. **提前决策**　调整 `connectionRound`，当 `probes[0]` 已明确失败且任意基线探针（`msftconnecttest` 或 `apple`）已验证通过时，立即取消剩余请求并返回 `""` 启动内核，不再等待另一个基线探针结束。
  3. **分阶段超时**。海外探针 1.5 秒内未建立 TCP 连接即结束。已连接或复用连接时允许 TLS 握手及响应继续至请求开始后 3 秒，基线仍为 1.5 秒，总预算仍为 4 秒。海外请求成功即待机，明确失败且基线通过即启动。若两项基线均失败，保留断网与门户保护，按剩余预算复核。见[实测记录](V0_1_0_PROGRESS.md#2026-12-15-智能连接复核)。
  4. **智能待机恢复**。已运行的内核保持运行。待机期间保留现有事件监听，默认路由变化、系统连通性变化或唤醒后合并事件再检测，不定时轮询。手动停止、切走智能模式或退出时取消监听与在途探测。丢弃换网前的过期结果。待机中更新档案等操作也需检查监听是否被意外取消。
- **验收要点**　补充单测覆盖探针判定、基线通过后的短路取消及超时路径；在受限直连双栈 WLAN（停用 `tun0`）实测冷启动与唤醒不再误入 `standby` 并正常启动内核；在可直连海外/透明代理网络实测仍进入 `standby`；断网与 Captive Portal 保持停核。
- **补充验收**　模拟海外响应在 1.5–3 秒间到达、基线成功但海外请求超时、待机后换网、同路由登录完成、睡眠唤醒、探测中手动停止。确认已手动停止的内核不会被事件重新拉起。

### V010-A09 Windows 智能待机监听注册失败

- **修复前**　[followDefaultRoutes](../cmd/gui/automatic_windows.go#L22) 忽略两项注册错误。若均失败，换网时可能只剩唤醒事件可用。此前透明代理 8 轮有 1 次 TLS 超时判为启动，这是独立的弱网风险。
- **实施与验收**　记录注册失败原因，仅重试失败项，间隔 1、2、4、8 秒。恢复后补测一次，继而保持事件驱动。分别模拟路由和连通性监听单独或同时失败，验证取消、换网和唤醒。

### V010-A05 Linux 延迟启动遇锁忙被跳过

- **修复前**　[Boot](../internal/manager/manager.go#L698) 等待 30 秒后仅尝试一次[非阻塞锁](../internal/manager/manager.go#L183)。[Debian](../cmd/cli/packaging/debian/sing-man-core-boot.service) 和 [OpenWrt](../cmd/cli/packaging/openwrt/sing-man-core-boot.init) 的启动助手均无失败重试。
- **实施与验收**　仅对锁忙退避重试 8 次，间隔从 1 秒递增至 4 秒，最多额外等待 27 秒。取得锁后复核取消标记、配置和运行状态。模拟启动第 30 秒仍有更新任务及等待中手动停止。

### V010-A06 Linux 自启设置部分生效

- **修复前**　[Debian](../internal/platform/platform.go#L106) 和 [OpenWrt](../internal/platform/openwrt/openwrt.go#L295) 分步切换两个启动项，[管理器](../internal/manager/manager.go#L671) 最后保存设置。第二步失败可能两项均关，保存失败则系统与记录不符。
- **实施与验收**　保存原有启动项和设置。切换服务或写入设置失败时回滚并回读，核对 Debian 与 OpenWrt 重启后实际行为和界面。

## 控制面板与操作反馈

### V010-U1 控制面板关闭异常

- **复现步骤**　在宽窗打开右上角控制面板，停止内核、下载配置、重新启动内核。在操作进行中及仪表盘恢复后分别打开面板，鼠标停在入口直到提示框出现。
- **验收要求**　未展开子菜单时，按一次 Esc、再次点击入口、点击面板外部（含仪表盘）均可关闭。键盘关闭后焦点返回入口，外部点击保留目标焦点。关闭面板不得中断后台操作。复核窄屏关闭按钮。
- **配置操作**　停核后更新配置，保持面板展开并直接启动。停核时验证删除确认框，启动后验证新建和编辑对话框，均取消退出。运行中禁止删除。另测面板内更新配置和切换模式仍可用。
- **验收范围**　宽窗入口收起时浮层应同步从 DOM 移除。共享组件通过浏览器回归后，在反馈问题的实际宿主复测。单独记录鼠标无法关闭和首次 Esc 被拦截两种现象。

### V010-A02 共享界面持续断联仍显示旧状态

- **修复前**　[WebUI](../cmd/cli/frontend/src/client.ts#L5) 请求上限 90 秒，常规轮询 60 秒，更新时 1.5 秒。只要超时前有另一次刷新排队，[useHost](../ui/src/ui/useHost.ts#L28) 就跳过不可用状态并立即重读。Edge 虚拟时钟每次推进 61 秒后对已有请求注入失败，连续 3 次后仍显示 Stopped。初次加载也可能停留在加载中。
- **实施与验收**　区分主动取消、读取失败与排队刷新，首次真实读取失败即提示失联，5 秒内暂停定时重试，联网与窗口恢复可立即刷新，读成功后恢复。覆盖首屏、更新中、后台切回和已有快照。

### V010-A07 配置更新错误影响后续提示

- **修复前**　[更新反馈](../ui/src/ui/ProfileConfiguration.tsx#L58) 只为成功设置过期时间。[错误映射](../ui/src/ui/ServiceHostWindow.tsx#L80) 依据上一次档案失败解释新错误。Edge 模拟配置下载失败，再让启动返回 service start failed，提示及控制面板均显示 Configuration update failed。
- **实施与验收**　按档案和命令区分错误。配置下载失败后依次启动、保存设置、切换档案及重试，核对消息条与通知准确对应当前操作。

### V010-A08 Windows 托盘错误通知丢失

- **修复前**　[托盘](../cmd/gui/main_windows.go#L274) 写入错误，[Snapshot](../cmd/gui/backend_windows.go#L447) 读取一次就清空。[useHost](../ui/src/ui/useHost.ts#L24) 只在 execute 中设置 notice。Edge 注入含错误的读取快照，未出现通知。Windows 原生托盘尚未实测。
- **实施与验收**　为通知设置唯一标识，前端接收后再确认消费。验证隐藏再显示、读取取消、重复读取及同类错误再次发生。

## 应用与内核更新

### V010-A01 Linux 应用更新失败后重试

- **修复前**　[版本行](../ui/src/ui/UpdateAction.tsx#L110) 将安装失败交给 [onRetry](../ui/src/ui/ServiceHostWindow.tsx#L160)。Edge 确认点击发送 `installUpdate/app`。[管理器](../internal/manager/manager.go#L589) 传空版本，[startUpdate](../internal/manager/updates.go#L388) 只接受 available。隔离 Go 测试将状态置为 installError、版本置为 0.1.0，返回 `check for an application update first`，状态仍为 installError。即使已有版本也会失败。[已有测试](../cmd/cli/tests/toolbar.cjs#L309) 只检查了此按钮的文字。
- **实施与验收**　失败后重新检查，重新展示目标版本与说明，用户确认后携带 expectedVersion 进入验签安装流程。覆盖版本缺失、任务中断、切换通道和重试成功。

### V010-A03 Windows 更新版本与确认目标不一致

- **修复前**　[前端](../ui/src/ui/ServiceHostWindow.tsx#L144) 只发送目标类型和选项。[应用更新](../cmd/gui/update_windows.go#L229) 再查最新版本，[Fetch](../cmd/gui/update_windows.go#L172) 的 expected 为空。[内核更新](../cmd/gui/update_windows.go#L100) 也重新解析最新包。在确认 A 前后上游发布 B，可能直接安装 B。签名正确仍不能保证用户确认过 B。
- **实施与验收**　同步修改共享契约和两端宿主适配器，传递已确认版本。应用与内核均校验目标，版本变化时刷新版本说明并重新确认。测试确认 A 后上游发布 B，首装未指定版本时仍按渠道选包。

### V010-A04 Windows 升级提交后清理失败误报

- **修复前**　[安装器](../cmd/gui/installer.nsi#L211) 替换程序、服务、卸载器并登记新版本后，若旧备份被占用，约 4 秒后从 cleanup_busy 转到 failed，跳过 rollback，再调用 [desktop-update-failed](../cmd/gui/installer.nsi#L275)。此时磁盘可能已经是新版。
- **实施与验收**　提交前失败时回滚，提交后清理失败显示延后清理说明，下次升级或卸载重试。[Windows CI](../.github/workflows/ci.yml) 在独立测试安装包中于提交后同时持有两个旧文件，核对退出码、备份哈希、程序与服务版本、卸载登记和桌面启动，再运行常规安装包验证清理。测试包不进入发行目录。

## 性能优化

### V010-F1 Linux 快照重复解析配置

- **修复前**　[Linux 快照](../internal/manager/manager.go#L229)读取服务状态、日志、配置摘要和档案缓存。覆盖开启且档案可用时，[能力判断](../internal/manager/configuration.go#L268)每次执行两次配置转换并丢弃输出。
- **实施与验收**　评估单独读取更新进度，按档案 ID 与内容摘要缓存覆盖能力，验证更新、切换、外部编辑后缓存失效。用同一组合成规则对比时间与分配量，并在 OpenWrt 复测。

### V010-F2 Windows GUI 重复刷新

- **修复前**　[Wails 适配器](../cmd/gui/frontend/src/main.tsx#L37)同时监听事件和每 3 秒定时读取快照，隐藏时仍会触发定时回调。
- **实施与验收**　以事件通知为主，将兜底轮询从 3 秒延长至 30 秒。隐藏时停表，恢复时立即重读。对比空闲读取次数、资源占用与漏事件后的恢复时间。

### V010-F3 WebUI 与 GUI 首包体积

- **修复前**　两套生产构建均触发 Vite 体积警告。重点测量 WebUI 登录首屏和首次进入配置编辑、更新说明的体验。
- **实施与验收**　评估配置编辑、更新说明按需加载。对比首屏和首次打开耗时、压缩体积，检查升级后旧页面加载资源。依据实测决定是否拆包。

## 依赖与工具链

### V010-D1 Go 构建工具链安全补丁

- **修复前**　[Windows](../.github/actions/windows-tools/action.yml#L13) 和 [Linux](../.github/actions/server-tools/action.yml#L13) 的 CI 从 go.mod 读取 Go 版本。区分项目最低版本、实际编译版本和公告涉及的代码路径。
- **实施与验收**　核对本机和 CI 实际 Go 版本，评估 1.26.12 或 1.27.5 及后续维护补丁。复查公告、执行模块校验、跨平台测试、静态检查和 Linux 竞态检测。

### V010-D2 Vite 开发依赖安全补丁

- **修复前**　共享 UI、Windows GUI 与 WebUI 使用同一版本的 Vite。优先评估修复安全公告的同系列补丁。
- **实施与验收**　三处 Vite 同步升级至至少 8.3.3 的兼容补丁，更新锁文件并验证冻结安装。复跑完整与生产依赖审计、三套构建及 Edge 回归。

### V010-D3 其余前端与 Go 依赖兼容性

- **修复前**　下表列出 2026-12-15 查询到的候选版本，最终选择以 CI 拉取、校验和兼容性测试为准。
- **实施与验收**　按下表分批评估 React、Fluent UI、图标、marked、类型与构建插件，以及 Go 直接和间接依赖。记录升级或保留理由。TypeScript 与 pnpm 跨主版本升级另行验证。

| 分类 | 锁定版本 → 候选版本 |
| --- | --- |
| UI | React 与 React DOM 19.3.0 → 19.3.1，@types/react 19.3.0 → 19.3.4，@types/react-dom 19.3.0 无变化 |
| 组件 | Fluent UI 9.74.7 → 9.75.3，图标 2.0.341 → 2.0.348，marked 18.0.5 → 18.4.2 |
| 构建 | Vite 8.3.0 → 8.4.3，plugin-react 6.1.1 → 6.3.1。TypeScript 5.9.3 → 7.0.2、pnpm 11.25.0 → 12.29.0 为跨主版本，建议另行验证 |
| Go 直接依赖 | go-winio 0.6.2 → 0.6.4，x/sys 0.48.0 → 0.51.0。Wails 3.1.0、uniseg 0.4.7 无变化 |
| Go 间接依赖 | websocket 1.8.14 → 1.8.16，purego 0.11.1 → 0.11.3，dbus/v5 5.2.2 → 5.2.4，x/term 0.46.0 → 0.49.0。go-ole 1.3.0 无变化 |

## 正式发行

### V010-R1 0.1.0 正式发布

- U1 已通过 Windows 实机复核。保留发布工作流的安装升级、签名和草稿校验。发布后用正式包完成 W1、A04 和 R1 的剩余验收，保留安装、升级、卸载和失败恢复记录，覆盖断网安装、Windows 系统代理恢复和 OpenWrt 原生服务。
- 按 [发布规范](DEVELOPMENT.md#发布) 推进 `0.1.0` 正式版版本号、变更日志与三平台发行验收。
- 依据 [RC1-S1](https://github.com/Leovikii/sing-man/blob/4355e2dc413a6c73b31136bf1e2a7ff913509c6d/docs/RC_1_PLAN.md#rc1-s1-发布签名)，自 `0.1.0` 起发布工作流停止生成旧版 `.manifest.sig`，仅发布 Ed25519 清单签名。
