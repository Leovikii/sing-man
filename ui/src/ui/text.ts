import type { Locale } from './types'

const en = {
  sampleConfig: 'Sample configuration',
  openConfigFile: 'Open local file', configReadError: 'Could not read the file.',
  configMissing: 'No downloaded configuration.', loadingConfig: 'Loading configuration…', retry: 'Retry',
  portLabels: { config: 'From config', common: 'Common ports', all: 'All ports' },
  modeLabels: { proxy: 'Proxy', tun: 'TUN', mixed: 'Dual' },
  modeNames: { proxy: 'System proxy', tun: 'Virtual network adapter (TUN)', mixed: 'System proxy + TUN' },
  messages: {
    configLoaded: 'Remote configuration loaded.', configValid: 'Configuration validated.', configuredPorts: 'Using ports from configuration.',
    networkWaiting: 'Smart Detect: Waiting for network connection...', networkReady: 'Smart Detect: Network is ready.', activeHome: 'Active profile: Home',
    sourceSaved: 'Configuration address saved.', startFailed: 'Startup failed. Check the core and configuration.',
    updateFailed: 'Configuration validation failed. The current configuration remains active.', started: 'Core started.', restarted: 'Core restarted.',
    stopped: 'Core stopped.', reconnected: 'Status refreshed.', configApplied: 'Configuration updated and applied.',
    configStaged: 'Configuration updated. It will apply on next start.', profileUpdated: 'Profile updated.', modeChanged: 'Connection mode changed.',
    portConfig: 'Switched to ports from configuration.', portCommon: 'Switched to common ports.', portAll: 'Switched to all ports.',
    operationFailed: 'The operation failed. Please try again.', permissionDenied: 'Permission denied.', configurationInvalid: 'Configuration is invalid.',
    configurationUpdateUnconfirmed: 'The update timed out. Refresh the profile status before retrying.',
    operationTimedOut: 'The operation timed out.', dashboardPreview: 'Dashboard is available from the connected host.',
  },
}

const zh: typeof en = {
  sampleConfig: '示例配置',
  openConfigFile: '打开本地文件', configReadError: '无法读取文件。',
  configMissing: '尚未下载配置。', loadingConfig: '正在读取配置…', retry: '重试',
  portLabels: { config: '按配置', common: '常用端口', all: '全部端口' },
  modeLabels: { proxy: '系统代理', tun: '虚拟网卡', mixed: '组合模式' },
  modeNames: { proxy: '系统代理', tun: '虚拟网卡', mixed: '系统代理＋虚拟网卡' },
  messages: {
    configLoaded: '已加载远程配置。', configValid: '配置校验通过。', configuredPorts: '分流端口按配置生效。',
    networkWaiting: '智能检测：正在等待网络连接…', networkReady: '智能检测：网络已就绪。', activeHome: '当前配置档案：Home',
    sourceSaved: '配置地址已保存。', startFailed: '启动失败。请检查核心和配置后重试。',
    updateFailed: '配置校验失败，继续使用当前配置。', started: 'sing-box 已启动。', restarted: 'sing-box 已重启。',
    stopped: 'sing-box 已停止。', reconnected: '已恢复连接。', configApplied: '配置已更新并生效。',
    configStaged: '配置已更新，下次启动时生效。', profileUpdated: '配置档案已更新。', modeChanged: '连接模式已切换。',
    portConfig: '已切换为按配置', portCommon: '已切换为常用端口', portAll: '已切换为全部端口',
    operationFailed: '操作失败，请重试。', permissionDenied: '权限不足。', configurationInvalid: '配置无效。',
    configurationUpdateUnconfirmed: '更新请求超时。请刷新档案状态后再重试。',
    operationTimedOut: '操作超时。', dashboardPreview: '连接宿主后可打开面板。',
  },
}

export type UiText = typeof en
export type UiMessage = keyof UiText['messages']
export const uiText: Record<Locale, UiText> = { en, 'zh-Hans': zh }
