# 0.1.0 正式版开发方案

基线 `0.1.0-rc.1`，目标 `0.1.0`。2026-12-15 启动开发，面向正式发行渠道交付。[验收台账](V0_1_0_PROGRESS.md) · [开发规范](DEVELOPMENT.md) · [RC 1 结项台账](https://github.com/Leovikii/sing-man/blob/4355e2dc413a6c73b31136bf1e2a7ff913509c6d/docs/RC_1_PROGRESS.md)

## V010-W1 Windows 智能自动连接探测修复与优化

- **已复现问题**　在 `smart`（智能自动连接）模式下，[启动探测](../cmd/gui/startup_windows.go) 使用 `https://clients3.google.com/generate_204` 判断当前网络是否可直接访问海外。2026-12-15 在中国电信双栈物理网卡（绕过 `tun0` 绑定物理源 IP）实测：
  - 国内 DNS（AliDNS）未污染 `clients3.google.com`（返回真实 A/AAAA 记录），而 `www.google.com` 正常污染。
  - 物理网卡 IPv4 直连 `https://clients3.google.com/generate_204` 超时，但 **IPv6 直连返回 `HTTP/1.1 204 No Content`**；同网卡 IPv6 直连 `https://www.google.com/generate_204` 超时（经代理返回 `204`）。
  - Go 默认 `http.Transport` 启用双栈 Happy Eyeballs，并发建连后经 IPv6 收到 `204`，触发 `connectionRound` 立刻返回 `"standby"`，导致程序在受限网络下误入「智能待机」而不启动内核。
- **方案选型**　继续采用 **HTTPS `204` 端到端探针**。相比纯 DNS（DoH/干净 DNS 下误判）、ICMP/纯 TCP（无法识别 SNI 阻断与门户劫持）或 GeoIP 接口（旁路由分流下易与实际直连能力不一致），HTTPS `204` 兼具零响应体、TLS 证书防伪造和真实端到端可达性校验。
- **改动范围**
  1. **更换海外直连探针**：将 `probes[0]` 从 `https://clients3.google.com/generate_204` 替换为 `https://www.google.com/generate_204`（国内 IPv4/IPv6 均稳定受阻，海外及旁路由下稳定返回 `204`）。
  2. **短路等待提速**：调整 `connectionRound`，当 `probes[0]` 已明确失败且任意基线探针（`msftconnecttest` 或 `apple`）已验证通过时，立即取消剩余请求并返回 `""` 启动内核，不再等待另一个基线探针结束。
  3. **收紧海外探针超时**：评估为 `probes[0]` 单独设置更紧凑的超时（约 `1000–1200 ms`，兼顾海外弱网容错与国内丢包黑洞时的冷启动/唤醒延迟），避免每次受限网络启动均等待满 `1500 ms`。
- **验收要点**　补充单测覆盖探针判定、基线通过后的短路取消及超时路径；在当前双栈物理网络（停用 `tun0`）实测冷启动与唤醒不再误入 `standby` 并正常启动内核；在可直连海外/透明代理网络实测仍进入 `standby`；断网与 Captive Portal 保持停核。

## V010-R1 0.1.0 正式发布

- 按 [发布规范](DEVELOPMENT.md#发布) 推进 `0.1.0` 正式版版本号、变更日志与三平台发行验收。
- 依据 [RC1-S1](https://github.com/Leovikii/sing-man/blob/4355e2dc413a6c73b31136bf1e2a7ff913509c6d/docs/RC_1_PLAN.md#rc1-s1-发布签名)，自 `0.1.0` 起发布工作流停止生成旧版 `.manifest.sig`，仅发布 Ed25519 清单签名。
