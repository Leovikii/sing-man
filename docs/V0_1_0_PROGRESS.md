# 0.1.0 正式版验收台账

`0.1.0` · 2026-12-15 启动开发 · **0/2 已验收**

[开发方案](V0_1_0_PLAN.md) · [开发规范](DEVELOPMENT.md) · [RC 1 结项台账](https://github.com/Leovikii/sing-man/blob/4355e2dc413a6c73b31136bf1e2a7ff913509c6d/docs/RC_1_PROGRESS.md)

| 优先级 | 编号 | 任务 | 状态 | 结项依据 |
| --- | --- | --- | --- | --- |
| P0 | V010-W1 | Windows 智能自动连接探测修复与优化 | 待开发 | 2026-12-15 已在当前双栈网络实测确认根因：`clients3.google.com/generate_204` 经 IPv6 直连返回 `204` 导致误入 `standby`。待实施修复、单测回归与实机验收。 |
| P0 | V010-R1 | 0.1.0 三平台正式发行验收 | 待开始 | 待完成 `0.1.0-rc.1` → `0.1.0` 升级（停签旧 `.manifest.sig`）、全新安装、卸载及正式渠道签名与元数据复核。 |

## 2026-12-15 问题核实记录

- **现象**：启用智能自动连接（`smart`）时，Windows 客户端在当前国内网络下误判网络状态并进入 `standby`（智能待机）。
- **代码定位**：[startup_windows.go](../cmd/gui/startup_windows.go#L29-L35) 与 [startup_windows.go](../cmd/gui/startup_windows.go#L74-L76) 仅在 `probes[0]`（`https://clients3.google.com/generate_204`）返回 `204` 时输出 `"standby"`；[automatic_windows.go](../cmd/gui/automatic_windows.go#L259-L266) 据此置为智能待机并停止自动连接。
- **实测证据**（中国电信双栈 `WLAN`，绕过 `tun0` 绑定物理源 IP）：
  - AliDNS（`dns.alidns.com`）：`clients3.google.com` 未被污染（`142.251.150–157.14`、`2001:4860:4826–482d:e00::`）；`www.google.com` 正常污染（`157.240.7.20`、`2001::1`）。
  - 物理网卡 IPv4 直连 `https://clients3.google.com/generate_204` 超时；物理网卡 IPv6 直连返回 `HTTP/1.1 204 No Content`。
  - 物理网卡 IPv6 直连 `https://www.google.com/generate_204` 超时；经代理访问返回 `HTTP/1.1 204 No Content`。
- **方案结论**：保留 HTTPS `204` 探针策略，将 `probes[0]` 换为 `https://www.google.com/generate_204`，并同步优化 `connectionRound` 的失败短路等待与海外探针超时，详见 [V010-W1](V0_1_0_PLAN.md#v010-w1-windows-智能自动连接探测修复与优化)。
