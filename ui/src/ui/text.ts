import type { DashboardModel, DesktopMode, Host, Locale, PortMode, Status } from './types'

export const portModes = ['config', 'common', 'all'] as const satisfies readonly PortMode[]
export const desktopModes = ['proxy', 'tun', 'mixed'] as const satisfies readonly DesktopMode[]

const en = {
  settings: 'Settings', home: 'Back to Home', close: 'Close', about: 'About', platform: 'Platform', appVersion: 'App version',
  core: 'Kernel version', general: 'General', appearance: 'Appearance', autoConnect: 'Auto connect', onClose: 'On close action',
  autostart: 'Start sing-box at boot', startupDelay: 'Startup delay', smart: 'Smart detect', always: 'Always', off: 'Off',
  ask: 'Ask', tray: 'Minimize to tray', quit: 'Quit', theme: 'Theme', system: 'System', light: 'Light', dark: 'Dark',
  language: 'Language', productDefault: 'Product default', profile: 'Profile', manageProfile: 'Manage profiles', selectProfile: 'Active profile',
  colors: 'Color scheme', schemes: { pink: 'Pink', mauve: 'Purple', blue: 'Blue' },
  refresh: 'Update profile', previewConfig: 'Preview configuration', sampleConfig: 'Sample configuration', mode: 'Mode', modeChoice: 'Proxy mode',
  openConfigFile: 'Open local file', configReadError: 'Could not read the file.',
  configMissing: 'No downloaded configuration.', loadingConfig: 'Loading configuration…', missingProfile: 'No profile selected', emptyProfiles: 'No profile found', missingSource: 'No address saved',
  noUpdate: 'Update', restore: 'Restore previous', confirmRestore: 'Restore the last working configuration?', cancel: 'Cancel',
  minimize: 'Minimize',
  profileName: 'Profile name', addProfile: 'Add profile', editProfile: 'Edit', removeProfile: 'Remove', saveProfile: 'Save profile',
  confirmRemoveProfile: 'Remove this profile?',
  logs: 'Logs', expandLogs: 'Expand logs', emptyLogs: 'No logs available.', serviceStatus: 'Service status', dashboard: 'Web UI',
  start: 'Start', stop: 'Stop', restart: 'Restart', retry: 'Retry', installCore: 'Install kernel',
  source: 'HTTPS configuration URL', save: 'Save address',
  invalidUrl: 'Enter an HTTPS address without embedded credentials.',
  status: { loading: 'Loading…', standby: 'Standby', stopped: 'Offline', running: 'Online', error: 'Error', unavailable: 'Status unavailable',
    coreMissing: 'Core missing', configMissing: 'Configuration missing', recovering: 'Recovering…', recoveryFailed: 'Recovery failed', permissionRequired: 'Authorization required', networkTimeout: 'Net Timeout' },
  operation: { start: 'Starting…', stop: 'Stopping…', restart: 'Restarting…', update: 'Updating…', retry: 'Checking status…', mode: 'Restarting…',
    restore: 'Restoring…', dashboard: 'Opening dashboard…', saveSource: 'Saving address…', selectProfile: 'Switching profile…', saveSettings: 'Saving settings…',
    saveProfile: 'Saving profile…', removeProfile: 'Removing profile…' },
  portLabels: { config: 'From config', common: 'Common ports', all: 'All ports' },
  modeLabels: { proxy: 'Proxy', tun: 'TUN', mixed: 'Mixed' },
  desktopRunning: { proxy: 'System Proxy', tun: 'TUN adapter', mixed: 'Mixed Routing' },
  traffic: { chart: 'Network speed', upload: 'Upload', download: 'Download' },
  messages: {
    configLoaded: 'Remote configuration loaded.', configValid: 'Configuration validated.', configuredPorts: 'Using ports from configuration.',
    networkWaiting: 'Smart Detect: Waiting for network connection...', networkReady: 'Smart Detect: Network is ready.', activeHome: 'Active profile: Home',
    sourceSaved: 'Configuration address saved.', startFailed: 'Startup failed. Check the core and active profile.',
    updateFailed: 'Profile validation failed. The current profile is still active.', started: 'Core started.', restarted: 'Core restarted.',
    stopped: 'Core stopped.', reconnected: 'Status refreshed.', configApplied: 'Configuration updated and applied.',
    configStaged: 'Configuration updated. It will apply on next start.', profileUpdated: 'Profile updated.', modeChanged: 'Connection mode changed.',
    portConfig: 'Switched to ports from configuration.', portCommon: 'Switched to common ports.', portAll: 'Switched to all ports.',
    operationFailed: 'The operation failed. Please try again.', permissionDenied: 'Permission denied.', configurationInvalid: 'Configuration is invalid.',
    operationTimedOut: 'The operation timed out.', restored: 'Previous configuration restored.', dashboardPreview: 'Dashboard is available from the connected host.',
  },
  preview: { title: 'sing-ui preview', settings: 'Preview settings', view: 'View', compare: 'Side by side', desktop: 'Desktop', web: 'WebUI', scenario: 'Scenario',
    scenarios: { standby: 'Standby', running: 'Running', 'start-failure': 'Startup failure', 'update-failure': 'Configuration update failure', unavailable: 'Status unavailable',
      'config-missing': 'Configuration missing', 'recovery-failure': 'Recovery failed' } },
}

const zh: typeof en = {
  settings: '设置', home: '返回首页', close: '关闭', about: '关于', platform: '平台', appVersion: '应用版本',
  core: '核心版本', general: '常规', appearance: '外观', autoConnect: '自动连接', onClose: '关闭时',
  autostart: 'sing-box 开机启动', startupDelay: '启动延迟', smart: '智能检测', always: '始终', off: '关闭',
  ask: '询问', tray: '最小化到托盘', quit: '退出', theme: '主题', system: '跟随系统', light: '浅色', dark: '深色',
  language: '界面语言', productDefault: '产品默认', profile: '配置档案', manageProfile: '管理配置档案', selectProfile: '当前配置档案',
  colors: '配色', schemes: { pink: '粉色', mauve: '紫色', blue: '蓝色' },
  refresh: '更新配置档案', previewConfig: '预览配置', sampleConfig: '示例配置', mode: '连接模式', modeChoice: '连接模式',
  openConfigFile: '打开本地文件', configReadError: '无法读取文件。',
  configMissing: '尚未下载配置。', loadingConfig: '正在读取配置…', missingProfile: '未选择配置', emptyProfiles: '暂无配置档案', missingSource: '未设置地址',
  noUpdate: '更新', restore: '恢复上一版', confirmRestore: '恢复上次可用的配置？', cancel: '取消',
  minimize: '最小化',
  profileName: '配置名称', addProfile: '添加配置', editProfile: '编辑', removeProfile: '删除', saveProfile: '保存配置',
  confirmRemoveProfile: '删除此配置档案？',
  logs: '日志', expandLogs: '展开日志', emptyLogs: '暂无日志。', serviceStatus: '服务状态', dashboard: '面板',
  start: '启动', stop: '停止', restart: '重启', retry: '重试', installCore: '安装核心',
  source: 'HTTPS 配置地址', save: '保存地址', invalidUrl: '请输入不含内嵌凭据的 HTTPS 地址。',
  status: { loading: '加载中…', standby: '待机', stopped: '已停止', running: '运行中', error: '启动失败', unavailable: '无法获取状态',
    coreMissing: '核心缺失', configMissing: '缺少配置', recovering: '恢复中…', recoveryFailed: '恢复失败', permissionRequired: '需要授权', networkTimeout: '网络连接超时' },
  operation: { start: '启动中…', stop: '停止中…', restart: '重启中…', update: '更新中…', retry: '正在查询状态…', mode: '重启中…',
    restore: '恢复中…', dashboard: '正在打开面板…', saveSource: '正在保存地址…', selectProfile: '正在切换配置…', saveSettings: '正在保存设置…',
    saveProfile: '正在保存配置…', removeProfile: '正在删除配置…' },
  portLabels: { config: '按配置', common: '常用端口', all: '全部端口' },
  modeLabels: { proxy: '代理', tun: 'TUN', mixed: '混合' },
  desktopRunning: { proxy: '系统代理', tun: 'TUN 网卡', mixed: '混合路由' },
  traffic: { chart: '网络速率', upload: '上传', download: '下载' },
  messages: {
    configLoaded: '已加载远程配置。', configValid: '配置校验通过。', configuredPorts: '分流端口按配置生效。',
    networkWaiting: '智能检测：正在等待网络连接…', networkReady: '智能检测：网络已就绪。', activeHome: '当前配置档案：Home',
    sourceSaved: '配置地址已保存。', startFailed: '启动失败。请检查核心和配置后重试。',
    updateFailed: '配置校验失败，继续使用当前配置。', started: 'sing-box 已启动。', restarted: 'sing-box 已重启。',
    stopped: 'sing-box 已停止。', reconnected: '已恢复连接。', configApplied: '配置已更新并生效。',
    configStaged: '配置已更新，下次启动时生效。', profileUpdated: '配置档案已更新。', modeChanged: '连接模式已切换。',
    portConfig: '已切换为按配置', portCommon: '已切换为常用端口', portAll: '已切换为全部端口',
    operationFailed: '操作失败，请重试。', permissionDenied: '权限不足。', configurationInvalid: '配置无效。',
    operationTimedOut: '操作超时。', restored: '已恢复上一版配置。', dashboardPreview: '连接宿主后可打开面板。',
  },
  preview: { title: 'sing-ui 前端预览', settings: '预览设置', view: '视图', compare: '并排对照', desktop: '桌面', web: 'WebUI', scenario: '演示场景',
    scenarios: { standby: '待机', running: '运行中', 'start-failure': '启动失败', 'update-failure': '配置更新失败', unavailable: '状态不可用',
      'config-missing': '缺少配置', 'recovery-failure': '恢复失败' } },
}

export type UiText = typeof en
export type UiMessage = keyof UiText['messages']
export const uiText: Record<Locale, UiText> = { en, 'zh-Hans': zh }

function webText(base: UiText, language: Locale): UiText {
  const chinese = language === 'zh-Hans'
  return {
    ...base,
    appVersion: chinese ? '前端版本' : 'Frontend version', core: chinese ? 'sing-box 版本' : 'sing-box version',
    profile: chinese ? '远程配置' : 'Remote configuration', manageProfile: chinese ? '编辑配置地址' : 'Edit configuration URL',
    selectProfile: chinese ? '打开远程配置' : 'Open remote configuration', refresh: chinese ? '立即更新远程配置' : 'Update configuration now',
    mode: chinese ? '端口范围' : 'Ports', modeChoice: chinese ? '端口范围' : 'Port scope', dashboard: chinese ? '面板' : 'Dashboard',
    status: { ...base.status, standby: chinese ? '已停止' : 'Stopped', stopped: chinese ? '已停止' : 'Stopped', running: chinese ? '运行中' : 'Running' },
    operation: { ...base.operation, mode: chinese ? '切换中…' : 'Applying…' },
    messages: {
      ...base.messages,
      startFailed: chinese ? base.messages.startFailed : 'Startup failed. Check the core and configuration.',
      updateFailed: chinese ? base.messages.updateFailed : 'Configuration validation failed. The current configuration remains active.',
    },
  }
}

const web: Record<Locale, UiText> = { en: webText(en, 'en'), 'zh-Hans': webText(zh, 'zh-Hans') }

export function textFor(host: Host, language: Locale = host === 'web' ? 'zh-Hans' : 'en') {
  return host === 'web' ? web[language] : uiText[language]
}

export function statusLabel(text: UiText, host: Host, status: Status, mode: string, pending: DashboardModel['pending']) {
  if (pending?.kind === 'retry' && status === 'recoveryFailed') return text.status.recovering
  if (pending) return text.operation[pending.kind]
  if (host === 'desktop' && status === 'running') return text.desktopRunning[mode as DesktopMode] ?? text.status.running
  return text.status[status]
}
