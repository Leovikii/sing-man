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
  const singleSource = configuration === 'source'
  let availableProfiles: HostProfile[] = singleSource ? [] : profiles.map(name => ({ id: name, name, address: `https://example.net/${name.toLowerCase()}.json` }))
  let model = createPreview(configuration, scenario)
  let settings: SettingsModel = singleSource ? { autostart: true, startupDelay: true } : {}
  let appearance = defaultPreferences
  let overrideInbounds = !singleSource
  let runningWithOverride = overrideInbounds
  let uploaded = scenario !== 'config-missing'
  let updatedAt = uploaded ? new Date(Date.now() - 120 * 60_000).toISOString() : null
  let backupAt: string | null = null
  const profileDownloaded = new Map(availableProfiles.map(({ id }) => [id, uploaded ? updatedAt : null]))

  const activateProfile = (id: string) => {
    const available = Boolean(profileDownloaded.get(id))
    if (!available && model.status === 'running') throw new HostError('configurationInvalid')
    const status = available ? (model.status === 'configMissing' ? 'stopped' : model.status) : 'configMissing'
    model = { ...model, profile: id, status }
  }

  const snapshot = (): HostSnapshot => ({
    status: model.status, mode: model.mode, source: singleSource ? model.source : undefined, coreVersion: model.coreVersion,
    activeProfileId: singleSource || !model.profile ? null : model.profile, profiles: availableProfiles, settings,
    inboundOverride: { editable: !singleSource, enabled: overrideInbounds, restartRequired: model.status === 'running' && runningWithOverride !== overrideInbounds },
    updatedAt: singleSource ? updatedAt : profileDownloaded.get(model.profile) ?? null,
    canRestoreConfiguration: singleSource && backupAt !== null, dashboard: { state: 'browserOnly' }, canManageProfiles: !singleSource,
    logs: model.logs.map(({ time, level, message }) => ({ time, level, message: { key: message } })),
    notice: model.notice ? { message: { key: model.notice.message }, intent: model.notice.intent } : undefined,
  })

  return {
    platform: singleSource ? 'OpenWrt' : 'Windows', appVersion: manifest.version,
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
    modeControl: singleSource ? { label: 'Ports', options: ['config', 'common', 'all'] }
      : { label: 'Mode', options: ['proxy', 'tun', 'mixed'], requiresInboundOverride: true },
    async read(signal) {
      await wait(90, signal)
      return snapshot()
    },
    async execute(command, signal) {
      await wait(command.kind === 'mode' && !singleSource && model.status !== 'running' ? 250 : 650, signal)
      model = { ...model, notice: null }
      if (command.kind === 'saveSource') {
        const address = configAddress(command.address)
        if (!address) throw new HostError('configurationInvalid')
        model = { ...model, source: address.href, notice: { message: 'sourceSaved', intent: 'success' } }
      } else if (command.kind === 'selectProfile') {
        if (!availableProfiles.some(profile => profile.id === command.id)) throw new HostError('configurationInvalid')
        activateProfile(command.id)
      } else if (command.kind === 'saveProfile') {
        const address = configAddress(command.address)
        const name = command.name.trim()
        if (singleSource || !address || !name) throw new HostError('configurationInvalid')
        if (command.id === null) {
          const id = command.requestId ?? crypto.randomUUID()
          const existing = availableProfiles.find(profile => profile.id === id)
          if (existing) {
            if (existing.name === name && existing.address === address.href) return snapshot()
            throw new HostError('configurationInvalid')
          }
          availableProfiles = [...availableProfiles, { id, name, address: address.href }]
          profileDownloaded.set(id, null)
          if (!model.profile) activateProfile(id)
        } else {
          if (!availableProfiles.some(item => item.id === command.id)) throw new HostError('configurationInvalid')
          availableProfiles = availableProfiles.map(item => item.id === command.id ? { ...item, name, address: address.href } : item)
        }
      } else if (command.kind === 'removeProfile') {
        if (singleSource || !availableProfiles.some(item => item.id === command.id)) throw new HostError('configurationInvalid')
        if (command.id === model.profile && model.status === 'running') throw new HostError('operationFailed')
        availableProfiles = availableProfiles.filter(item => item.id !== command.id)
        profileDownloaded.delete(command.id)
        if (command.id === model.profile) activateProfile('')
      } else if (command.kind === 'saveSettings') {
        settings = { ...command.settings }
      } else if (command.kind === 'setInboundOverride') {
        if (singleSource) throw new HostError('operationFailed')
        overrideInbounds = command.enabled
      } else {
        if (command.kind === 'mode' && !singleSource && !overrideInbounds) throw new HostError('operationFailed')
        if (command.kind === 'restore' && backupAt === null) throw new HostError('configurationInvalid')
        const time = new Date().toLocaleTimeString('en-GB')
        model = finishOperation(model, command, time)
        if (model.status === 'running' && (command.kind === 'start' || command.kind === 'restart')) runningWithOverride = overrideInbounds
        if (command.kind === 'update' && model.notice?.intent !== 'error') {
          backupAt = updatedAt
          updatedAt = new Date().toISOString()
          uploaded = true
          if (!singleSource && model.profile) profileDownloaded.set(model.profile, updatedAt)
          if (model.status === 'configMissing') model = { ...model, status: 'stopped' }
        } else if (command.kind === 'restore') {
          updatedAt = backupAt
          backupAt = null
        }
      }
      return snapshot()
    },
    async readConfiguration(profileId, signal) {
      await wait(130, signal)
      if (singleSource) return uploaded ? previewConfiguration(configuration, '') : null
      if (!profileId || !profileDownloaded.get(profileId)) return null
      const profile = availableProfiles.find(item => item.id === profileId)
      if (!profile) return null
      return { ...previewConfiguration(configuration, profileId), filename: `${profile.name.toLowerCase()}.json` }
    },
  }
}
