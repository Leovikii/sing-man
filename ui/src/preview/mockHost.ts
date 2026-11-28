import manifest from '../../package.json' with { type: 'json' }
import { configAddress, HostError, initialSettings, type FrontendHost, type HostProfile, type HostSnapshot } from '../ui/host.ts'
import type { Host } from '../ui/types'
import { previewConfiguration, profiles } from './configurations.ts'
import { createPreview, finishOperation, type Scenario } from './model.ts'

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

export function createMockHost(kind: Host, scenario: Scenario): FrontendHost {
  const web = kind === 'web'
  let availableProfiles: HostProfile[] = web ? [] : profiles.map(name => ({ id: name, name, address: `https://example.net/${name.toLowerCase()}.json` }))
  let model = createPreview(kind, scenario)
  let settings = { ...initialSettings }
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
    status: model.status, mode: model.mode, source: model.source, coreVersion: model.coreVersion,
    activeProfileId: web || !model.profile ? null : model.profile, profiles: availableProfiles, settings,
    updatedAt: web ? updatedAt : profileDownloaded.get(model.profile) ?? null,
    canRestoreConfiguration: web && backupAt !== null, canOpenDashboard: true, canManageProfiles: !web,
    traffic: model.traffic,
    logs: model.logs.map(({ time, level, message }) => ({ time, level, message: { key: message } })),
    notice: model.notice ? { message: { key: model.notice.message }, intent: model.notice.intent } : undefined,
  })

  return {
    kind, platform: web ? 'OpenWrt' : 'Windows', appVersion: manifest.version,
    async read(signal) {
      await wait(90, signal)
      return snapshot()
    },
    async execute(command, signal) {
      await wait(command.kind === 'mode' && !web && model.status !== 'running' ? 250 : 650, signal)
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
        if (web || !address || !name) throw new HostError('configurationInvalid')
        if (command.id === null) {
          const id = crypto.randomUUID()
          availableProfiles = [...availableProfiles, { id, name, address: address.href }]
          profileDownloaded.set(id, null)
          if (!model.profile) activateProfile(id)
        } else {
          if (!availableProfiles.some(item => item.id === command.id)) throw new HostError('configurationInvalid')
          availableProfiles = availableProfiles.map(item => item.id === command.id ? { ...item, name, address: address.href } : item)
        }
      } else if (command.kind === 'removeProfile') {
        if (web || !availableProfiles.some(item => item.id === command.id)) throw new HostError('configurationInvalid')
        if (command.id === model.profile && model.status === 'running') throw new HostError('operationFailed')
        availableProfiles = availableProfiles.filter(item => item.id !== command.id)
        profileDownloaded.delete(command.id)
        if (command.id === model.profile) activateProfile(availableProfiles[0]?.id ?? '')
      } else if (command.kind === 'saveSettings') {
        settings = { ...command.settings }
      } else {
        if (command.kind === 'restore' && backupAt === null) throw new HostError('configurationInvalid')
        const time = new Date().toLocaleTimeString('en-GB')
        model = finishOperation(model, command, time)
        if (command.kind === 'update' && model.notice?.intent !== 'error') {
          backupAt = updatedAt
          updatedAt = new Date().toISOString()
          uploaded = true
          if (!web && model.profile) profileDownloaded.set(model.profile, updatedAt)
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
      if (web) return uploaded ? previewConfiguration(kind, '') : null
      if (!profileId || !profileDownloaded.get(profileId)) return null
      const profile = availableProfiles.find(item => item.id === profileId)
      if (!profile) return null
      return { ...previewConfiguration(kind, profileId), filename: `${profile.name.toLowerCase()}.json` }
    },
  }
}
