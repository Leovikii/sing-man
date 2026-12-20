import manifest from '../../package.json' with { type: 'json' }
import { configAddress, HostError, type FrontendHost, type HostProfile, type HostSnapshot } from '../ui/host.ts'
import { defaultPreferences, type AppearancePreferences, type SettingsModel } from '../ui/types.ts'
import { previewConfiguration, profiles } from './configurations.ts'
import { createPreview, finishOperation, type ConfigurationFixture, type Scenario } from './model.ts'

function wait(milliseconds: number, signal: AbortSignal) {
  if (signal.aborted) return Promise.reject(signal.reason)
  return new Promise<void>((resolve, reject) => {
    const abort = () => { clearTimeout(timer); reject(signal.reason) }
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', abort)
      resolve()
    }, milliseconds)
    signal.addEventListener('abort', abort, { once: true })
  })
}

export function createMockHost(configuration: ConfigurationFixture, scenario: Scenario): FrontendHost {
  const openwrt = configuration === 'openwrt'
  let availableProfiles: HostProfile[] = profiles.map(name => ({ id: name, name, source: 'subscription', address: `https://example.net/${name.toLowerCase()}.json` }))
  let model = createPreview(configuration, scenario)
  let settings: SettingsModel = { accelerate: true, ...(openwrt ? { autostart: true, startupDelay: true } : {}) }
  let appearance = defaultPreferences
  let overrideInbounds = !openwrt
  let runningWithOverride = overrideInbounds
  const updatedAt = scenario === 'config-missing' ? null : new Date(Date.now() - 120 * 60_000).toISOString()
  const profileDownloaded = new Map(availableProfiles.map(({ id }) => [id, updatedAt]))
  const originals = new Map<string, string>()
  const allPorts = new Map<string, boolean>()
  const logLevels = new Map<string, string>()
  let overridesEnabled = true

  const activateProfile = (id: string) => {
    const available = Boolean(profileDownloaded.get(id))
    if (!available && model.status === 'running') throw new HostError('configurationInvalid')
    const status = available ? (model.status === 'configMissing' ? 'stopped' : model.status) : 'configMissing'
    const mode = openwrt ? allPorts.get(id) ? 'all' : 'config' : model.mode
    model = { ...model, profile: id, status, mode }
  }

  const snapshot = (): HostSnapshot => ({
    status: model.status, mode: model.mode, coreVersion: model.coreVersion,
    configOverrides: openwrt && profileDownloaded.get(model.profile) ? overridesEnabled : undefined,
    portOverride: openwrt && overridesEnabled && profileDownloaded.get(model.profile) ? model.mode === 'all' : undefined,
    logLevelOverride: openwrt && overridesEnabled && profileDownloaded.get(model.profile) ? logLevels.get(model.profile) ?? '' : undefined,
    activeProfileId: model.profile || null, profiles: availableProfiles.map(p => ({ ...p, updatedAt: profileDownloaded.get(p.id) ?? undefined })), settings,
    inboundOverride: { editable: !openwrt, enabled: overrideInbounds, restartRequired: model.status === 'running' && runningWithOverride !== overrideInbounds },
    updatedAt: profileDownloaded.get(model.profile) ?? null,
    dashboard: { state: 'browserOnly' }, canManageProfiles: true, canRestart: Boolean(model.profile),
    logs: model.logs.map(({ time, level, message }) => ({ time, level, message: { key: message } })),
    notice: model.notice ? { message: { key: model.notice.message }, intent: model.notice.intent } : undefined,
  })

  return {
    platform: openwrt ? 'OpenWrt' : 'Windows', appVersion: manifest.version,
    preferences: {
      async read() {
        try {
          const saved = localStorage.getItem('sing-man.preview.preferences')
          if (saved) appearance = JSON.parse(saved) as AppearancePreferences
        } catch { /* The simulator can also retain preferences in memory. */ }
        return appearance
      },
      async save(preferences) {
        appearance = preferences
        try { localStorage.setItem('sing-man.preview.preferences', JSON.stringify(preferences)) } catch { /* Keep the simulated state. */ }
      },
    },
    modeControl: openwrt ? undefined : { label: 'Mode', options: ['proxy', 'tun', 'mixed'], requiresInboundOverride: true },
    async read(signal) {
      await wait(90, signal)
      return snapshot()
    },
    async execute(command, signal) {
      await wait(command.kind === 'mode' && !openwrt && model.status !== 'running' ? 250 : 650, signal)
      model = { ...model, notice: null }
      if (command.kind === 'selectProfile') {
        if (!availableProfiles.some(profile => profile.id === command.id)) throw new HostError('configurationInvalid')
        activateProfile(command.id)
      } else if (command.kind === 'saveProfile') {
        const { source, content } = command
        const address = source === 'local' ? undefined : configAddress(command.address)?.href
        const name = command.name.trim()
        const id = command.id ?? command.requestId ?? crypto.randomUUID()
        const old = availableProfiles.find(item => item.id === id)
        if (command.expectedRevision !== undefined && command.expectedRevision !== (profileDownloaded.get(id) ?? '')) {
          return { ...snapshot(), notice: { intent: 'error', message: { text: 'configuration changed outside Sing Man' } } }
        }
        if (!name || (command.id && !old) || (source === 'local' ? !content && !originals.has(id) : !address)) throw new HostError('configurationInvalid')
        if (old && !command.id && (old.name !== name || old.address !== address || old.source !== source)) throw new HostError('configurationInvalid')
        const next = { id, name, address, source }
        if (content) {
          JSON.parse(content)
          originals.set(id, content)
        } else if (source !== 'local') originals.delete(id)
        if (!old || address !== old.address || source !== old.source || content) profileDownloaded.set(id, new Date().toISOString())
        if (availableProfiles.length === 0) activateProfile(id)
        availableProfiles = old ? availableProfiles.map(item => item.id === id ? next : item) : [...availableProfiles, next]
      } else if (command.kind === 'removeProfile') {
        if (!availableProfiles.some(item => item.id === command.id)) throw new HostError('configurationInvalid')
        if (command.id === model.profile && model.status === 'running') throw new HostError('operationFailed')
        availableProfiles = availableProfiles.filter(item => item.id !== command.id)
        originals.delete(command.id)
        profileDownloaded.delete(command.id)
        allPorts.delete(command.id)
        logLevels.delete(command.id)
        if (command.id === model.profile) activateProfile('')
      } else if (command.kind === 'saveSettings') {
        settings = { ...settings, ...command.settings }
      } else if (command.kind === 'setAccelerate') {
        settings = { ...settings, accelerate: command.accelerate }
      } else if (command.kind === 'setInboundOverride') {
        if (openwrt) throw new HostError('operationFailed')
        overrideInbounds = command.enabled
      } else if (command.kind === 'setConfigOverrides') {
        if (!openwrt || !profileDownloaded.get(model.profile)) throw new HostError('operationFailed')
        overridesEnabled = command.value === 'on'
      } else if (command.kind === 'setLogLevel') {
        if (!openwrt || !overridesEnabled || !profileDownloaded.get(model.profile)) throw new HostError('operationFailed')
        logLevels.set(model.profile, command.value)
      } else if (command.kind === 'cleanDirectory' || command.kind === 'removeCore' || command.kind === 'setUpdatePreview' || command.kind === 'checkUpdate' || command.kind === 'installUpdate' || command.kind === 'cancelDownload' || command.kind === 'setIPv6Override') {
        throw new HostError('operationFailed')
      } else {
        if (command.kind === 'mode' && openwrt && !overridesEnabled) throw new HostError('operationFailed')
        if (command.kind === 'mode' && !openwrt && !overrideInbounds) throw new HostError('operationFailed')
        if (command.kind === 'update' && !availableProfiles.some(p => p.id === (command.id ?? model.profile) && p.source !== 'local')) throw new HostError('configurationInvalid')
        const time = new Date().toLocaleTimeString('en-GB')
        model = finishOperation(model, command, time)
        if (model.status === 'running' && (command.kind === 'start' || command.kind === 'restart')) runningWithOverride = overrideInbounds
        if (command.kind === 'mode' && openwrt) allPorts.set(model.profile, model.mode === 'all')
        if (command.kind === 'update' && model.notice?.intent !== 'error') {
          profileDownloaded.set(command.id ?? model.profile, new Date().toISOString())
          if ((!command.id || command.id === model.profile) && model.status === 'configMissing') model = { ...model, status: 'stopped' }
        }
      }
      return snapshot()
    },
    async previewDraft(input, signal) {
      await wait(130, signal)
      const raw = input.source === 'local' ? input.content : previewConfiguration(configuration, model.profile).content
      try { return { content: JSON.stringify(JSON.parse(raw ?? ''), null, 2) } }
      catch { return { error: 'Invalid configuration' } }
    },
    async readConfiguration(profileId, signal, preview) {
      await wait(130, signal)
      if (!profileId || !profileDownloaded.get(profileId)) return null
      const profile = availableProfiles.find(item => item.id === profileId)
      if (!profile) return null
      const sample = previewConfiguration(configuration, profileId)
      const content = originals.get(profileId) ?? sample.content
      return preview ? { content: JSON.stringify(JSON.parse(content), null, 2) } : { revision: profileDownloaded.get(profileId) ?? undefined, content }
    },
  }
}
