# Beta 1 验收台账

`0.1.0-beta.1` · **6/11 已完成**（1 项无限期推迟）

[开发方案](BETA_1_PLAN.md) · [开发规范](DEVELOPMENT.md) · [Alpha 10 结项台账](https://github.com/Leovikii/sing-man/blob/31b5c963e24fa24d84bc5cc2778cbaf8c718cacb/docs/ALPHA_10_PROGRESS.md)

| 阶段 | 编号 | 任务 | 状态 | 验收结论 |
| --- | --- | --- | --- | --- |
| P0 | B1-C1 | 简化端口覆盖为通用布尔裁剪（兼容单 UDP 及嵌套规则） | 已完成 | 旧 TCP+UDP、单协议、嵌套和独立顶层规则回归通过。指定目录的 win、linux、momo、android 模板验证通过，server/vlan 无覆盖能力。Windows 桥接模板继续由 Linux 拒绝。单端口标量 `port` 兼容归入 `B1-C2`。 |
| P0 | B1-W2 | Windows 睡眠唤醒与启动无网络自动连接恢复 | S0 保活通过，待补测断网自连 | Windows 原生回归覆盖饱和管道、待机状态暂存与补发、探测超时保留管道和迟到回复、窗口唤醒消息、路由去重及手动停止。物理机 S0（Modern Standby）实测通过：两轮新型待机（含 12:18–15:28 合盖 3 小时 10 分钟）后 `sing-man`、`sing-man-service`、`sing-box` 进程 PID 全程保活未重启、无 SCM 7034、连接可用；待补测断网冷启动恢复 Wi-Fi 自动连接。 |
| P0 | B1-U1 | 共享前端状态守卫、更新并发锁与安全渲染加固 | 已完成 | Windows 代理恢复失败守卫、共享前端 14 项测试及 GUI/WebUI 类型检查和构建通过。 |
| P0 | B1-S1 | Linux/OpenWrt 服务端会话安全与生命周期边界修复 | 已完成 | Linux 回归覆盖登出仅撤销当前登录派生的面板会话、独立二进制删除生效配置的自启处理、配置目录重建及保留配置时恢复自启。真实设备包操作归 B1-R1。 |
| P0 | B1-W3 | Windows 笔记本能耗优化、低频更新与服务稳定性收口 | 稳态基线通过，待 B1-W4 后补验可见态 | Windows GUI 只显示程序日志，服务只发送必要的内核和 Dashboard 状态。原生回归覆盖普通流量、版本缓存、停止和重启排队超时、未确认退出、握手恢复事件、UTF-8 诊断、温和停止和 Job Object 回退。物理机实测（`sing-box` 跑流量 10 秒 CPU 453 ms、写 63 次期间）：`sing-man-service` 私有工作集 `1.05 MiB`（总 `9.33 MiB`，≤ 10 MB 目标）、10 秒 CPU `0 ms`、I/O 读写 `0`；窗口可见态 60s 低频探测待 `B1-W4` 修复后补验。 |
| P0 | B1-W4 | 修复 Windows GUI 跨权限面板监听归属校验导致超时 | 待开发 | 实机复现普通用户 GUI 调用 `OwnsListenerInstance` 访问 `LocalSystem` `sing-box` 报 `ERROR_ACCESS_DENIED`，导致面板恒报就绪超时；待修复并物理机回归直连与托管面板。 |
| P1 | B1-W5 | 修复 Windows 安装与卸载程序中文文案乱码 | 待开发 | `installer.nsi` 为无 BOM UTF-8 且 `build.ps1` 调用 `makensis` 漏传 `/INPUTCHARSET UTF8`，英文构建机编译自定义中文 `LangString` 乱码；待补参数并在中文 Windows 验收卸载确认页。 |
| P0 | B1-S2 | 复审回归与跨平台边界收口 | 已完成 | Debian WSL 全量 Go 竞态测试与静态检查通过。另以 root 验证配置父目录缺失时有备份可重建、无备份可继续回滚，以及拒绝符号链接。空主机名重定向、前端测试、Shell 版本校验、产物比对和 usign 验签回归通过。 |
| P1 | B1-C2 | 共享更新安全、Windows 下载加速策略对齐与服务细节加固 | 已完成 | Windows/Linux 自动测试覆盖签名包暂存与篡改拒绝、防降级、稳定通道、私有源重定向边界及单端口标量。Shell 安装脚本重新生成并比对，usign 验签、篡改拒绝和 manifest 格式回归通过。提权安装与原位升级归 B1-R1。 |
| P1 | B1-U2 | WebUI 登录与首次设密页视觉及异常态优化 | 已完成 | WebUI 类型检查、构建及前端测试通过。Edge 回归覆盖登录、首次设密和连接失败的宽窄布局、浅色/深色/高对比度、密码显隐与中英文可访问名称。 |
| P1 | B1-R1 | 三平台安装、原位升级与发布验收 | 待验收 | — |
| — | B1-W1 | Windows 内核服务兼容 Dashboard 模板目录写法 | 无限期推迟 | 暂不在 `0.1.0-beta.1` 落地，模板侧使用单层目录名即可通过校验；重启简化方案见 [B1-W1](BETA_1_PLAN.md#b1-w1-windows-dashboard-模板兼容性无限期推迟)。 |
