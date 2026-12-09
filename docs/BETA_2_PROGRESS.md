# Beta 2 验收台账

`0.1.0-beta.2` · **1/5 已完成**

[开发方案](BETA_2_PLAN.md) · [开发规范](DEVELOPMENT.md) · [Beta 1 结项台账](https://github.com/Leovikii/sing-man/blob/0f16288febbe829ff243d7877fb75f0e0a95fb46/docs/BETA_1_PROGRESS.md)

| 阶段 | 编号 | 任务 | 状态 | 验收结论 |
| --- | --- | --- | --- | --- |
| P0 | B2-W1 | Windows 断网与睡眠自动暂停内核并在恢复网络后重建连接 | 部分验收 | 三项审计修复及原生回归通过。物理机（`0.1.0-beta.2`，S0 Modern Standby）实测通过：① 短时合盖不断网（10:58:30–11:04:06）三进程保活未误停；② 待机断网（11:27:07 合盖、11:28:36 `Kernel-Power 172: Disconnected`）自动暂停旧核（PID `23644`），11:50:00 唤醒后无 `WLAN-AutoConfig 4003` 重置驱动，8 秒内（11:50:08）自动拉起新核（PID `18924`）且 Dashboard 返回 `200 OK`（1.1 ms）；③ 稳态 `sing-man-service` 私有工作集 `3.25–3.98 MiB`（≤ 10 MB）、10 秒 CPU `0 ms`。尚余真实 Captive Portal 认证页、断网冷启动及停核后服务 12 秒空闲退出待补验。 |
| P1 | B2-W2 | Windows 允许 GUI 随当前用户权限自然启动（兼容提权桌面与管理员启动） | 已实现，待设备验收 | Windows 原生回归通过。中完整性桌面实际验证托盘启动、重复启动唤醒原 WebView2、更新退出及读取 121 个 AppContainer；单测覆盖令牌分流与 UWP 保存路径。待高完整性桌面、同用户跨权限交接、实际 UAC 保存和提权写入，以及隔离安装升级。 |
| P1 | B2-S1 | Linux/OpenWrt WebUI 面板缓存与低频轮询实机验收（承接 B1-S3） | 已完成 | 当前工作树构建通过 Debian WSL（sing-box 1.14.8）和 WSL 内 QEMU OpenWrt 25.12.6（sing-box 1.14.6，procd/ubus）验收。Debian 于 2.704 秒命中缓存、3.258 秒重新解析，OpenWrt 对应为 2.638 和 3.293 秒。两端替换原监听端口归属后均返回 502，替代监听器收到 0 字节 HTTP 数据，恢复后返回 200。Edge 加载代理面板，三次快照均为 200 且面板为 `ready`。Debian 间隔为 60.013 和 60.005 秒，OpenWrt 为 60.005 和 60.003 秒。 |
| P1 | B2-S2 | CLI 安装脚本交互菜单简化与下载加速默认关闭 | 已实现，待发布验收 | 脚本默认直连，支持 `--accelerate`；预览入口选最新合格版本。菜单、代理 403/404 提示、跨渠道选版、产物一致性、ShellCheck 及签名回归通过。正式包安装与原位升级归 B2-R1。 |
| P1 | B2-R1 | 三平台安装、原位升级与发布验收 | 部分验收 | Debian WSL 与 OpenWrt VM 的 Beta 2 候选包通过全新安装和从公开 Beta 1 原位升级，WebUI 健康检查通过、配置摘要一致；Windows CI 通过全新安装及同版本注册升级。Windows 物理机完成从 Beta 1 原位升级至 `0.1.0-beta.2` 实测：版本号与卸载注册表同步、既有档案与 `autoConnect=smart` 保留、`sing-man-service` 正常、Dashboard `200 OK`、S0 断网唤醒自动暂停与 8 秒恢复通过。待核对正式发布包签名清单与剩余 `B2-W1`/`B2-W2` 边角项。 |
