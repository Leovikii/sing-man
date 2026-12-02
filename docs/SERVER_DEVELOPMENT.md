# 服务端开发规范

OpenWrt 用 procd，Debian 用 systemd。两者共用 Go 程序、浏览器和 SSH 入口。`cmd/sing-man` 组装 CLI，`internal/server` 管理 HTTPS、会话及面板代理，`internal/manager` 管理设备状态及任务，`internal/platform` 封装系统操作。 [构建和测试](DEVELOPMENT.md#服务端)

## 独立脚本边界

OpenWrt 的内核版本检查、官方 APK 下载与校验由服务端 Go 实现，服务控制由 Go 平台适配器调用原生 procd、UCI 和 ubus。服务端的构建、包内容和运行均不得依赖 `sm.sh`、其源码或任何由其源码生成的 worker。验收时，在未安装两份独立下载脚本的设备上完成 WebUI 和 CLI 的内核维护操作。 [脚本说明](../shell/README.md#bash-toolkit)

## 权限与访问

- 无特权的 `serve` 经受限 Unix socket 调用特权 `worker`。校验 socket 权限、对端身份及固定消息类型。原生命令使用固定程序和独立参数，设置超时。SSH 与 WebUI 的写入走同一操作和设备锁。
- 登录限速并限制请求体。管理 UI 和 API 验证 Host，会话 Cookie 使用 `Secure`、`HttpOnly` 和 `SameSite`，写请求校验源和 CSRF。配置原文、日志、命令及任务结果均要求认证。 [HTTP 路由](../server/internal/server)
- Dashboard 同源代理仅访问验证属于当前核心的回环端点，限定资源路径、方法及实时连接，隔离管理与核心 API。内核停机或面板失联时，配置、日志与维护仍可用。 [宿主接入](FRONTEND_HOST.md#dashboard-接入)
- 订阅仅接受 HTTPS，拒绝 URL 内嵌凭据，每一跳检查重定向、地址及大小。默认拒绝回环、链路本地和内网地址。私有订阅需管理员逐主机授权，错误、响应和日志不暴露令牌、密钥或请求头。 [用户配置](SERVER.md)

## 配置与设备状态

- `/etc/sing-man/` 保存管理配置和档案原文。OpenWrt 用 `/usr/lib/sing-man/state/` 保存事务及回退包，Debian 用 `/var/lib/sing-man/`。socket 与临时调度信息放在运行目录。写入校验路径归属，使用同文件系统临时文件、`fsync` 和原子改名。
- SSH 初始化绑定指定管理地址，默认 HTTPS 端口 `8443`。密码交互输入不回显，自动化走标准输入，设备保存加盐哈希。更换监听时校验证书、地址和端口，验证健康后才提交。密码重置使旧会话失效。 [SSH 用法](SERVER.md#install)
- 接管原生 sing-box 前确认包来源、配置路径、自启及运行状态。OpenWrt 尊重 UCI `conffile` 和 `workdir`，从 `ubus` 确认状态，日志用有限容量的 `logread`。Debian 使用 systemd 与 journalctl。设备查询失败时报告状态不可用。
- 自启与当前运行状态分别读取。更改自启保持运行状态。OpenWrt 原生启动链接与延迟任务互斥，到期持锁复核开关。手动停止取消本次延迟任务，卸载管理程序时恢复原生自启方式。
- 读取当前档案原文生成候选，通过 `sing-box check` 后，持锁复核原配置摘要，原子替换。运行中等新版确认就绪后提交，失败恢复配置和原运行状态。删除当前已生效档案前须停机。 [端口覆盖](DEVELOPMENT.md#不限端口覆盖)

## 安装、更新与恢复

- 安装脚本可直连或使用指定 HTTPS 下载中转。签名清单绑定产品、版本、平台、架构、文件名、大小和 SHA-256。安装包前验签。OpenWrt 首次安装使用固定的上游 sing-box 清单，Debian 使用签名 APT 源。保留已有核心来源，来源或回退材料不明时关闭相应更新动作。 [发布密钥](RELEASE.md#签名)
- 在独立于 WebUI 的进程持锁更新。预检依赖、磁盘、版本、旧包和配置，保存事务记录后变更设备。WebUI 可在页面刷新后按任务 ID 续读。确认目标版本、核心或管理进程就绪后提交，失败从本地包与配置快照回退。恢复受阻时保留材料及 SSH 恢复入口。
- OpenWrt 固件保留清单包含配置和凭据。刷机前用 `sysupgrade -l` 检查，刷机后重装包、核对内核来源，确认配置有效后恢复运行。 [设备维护](SERVER.md#update-recover-and-uninstall)
