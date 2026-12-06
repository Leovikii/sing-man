# Alpha 9 开发进度台账

`0.1.0-alpha.9` · 开发结项，实机测试通过 · 2026-12-06

[开发方案](ALPHA_9_PLAN.md) · [变更记录](CHANGELOG.md#010-alpha9) · [GitHub Release](https://github.com/Leovikii/sing-man/releases/tag/v0.1.0-alpha.9)

## 已完成与验收证据

| 范围 | 验收结果 |
| --- | --- |
| WebUI 与 Dashboard | Debian 和 OpenWrt 实际安装后验证浏览器首次设密、30 天 Cookie 和 SSH 重置失效。Go 和 Chromium 覆盖 Origin 校验、独立面板来源、一次性链接和设置切换时 iframe 保活。 |
| Linux 安装与卸载 | Debian 13 和 OpenWrt 25.12.6 QEMU 验证干净安装、旧版完整卸载后重装、活跃设备锁拒绝、陈旧事务清理及缺少程序时的卸载兜底。OpenWrt 验证缺少 `sing-box.main` 时仍可接管既有服务及延迟启动。旧版残留处置见 [服务端指南](SERVER.md#update-recover-and-uninstall)。 |
| Windows | 原生 Go 覆盖真实内核生命周期、双栈监听归属及 UWP 枚举。隔离 NSIS 覆盖固定目录、同版本登记目录替换、文件占用重试、`.old` 兜底和完整卸载。原生 WebView2 验证官方内核下载与进度通知。 |
| 下载与前端 | 两个 Linux 快照下载并安装官方 sing-box 1.14.8，使用签名 DEB/APK 验证限速进度、损坏包拒绝、重试及结束清理。Windows 内核和程序两条通知路径通过原生 Go 回归。Chromium 验证下载、重试和安装状态及设置页单一入口。 |
| 实机与交付 | 用户确认包含下载进度与重复按钮修复的本批安装包实测通过。发版使用 `main` 上的 Release 工作流核对最终安装包、签名清单及公开附件。 |

## 后续事项

- A9-S1 内核下载信任链继续暂缓。
- Windows 跨完整性 IPC、UAC 批量操作、Mica 和缺失 WebView2 的联网首装等专项没有单项实测记录。测试通过按用户确认的范围记录。

历史任务状态和逐项记录可在 Git 历史及开发方案中查阅。
