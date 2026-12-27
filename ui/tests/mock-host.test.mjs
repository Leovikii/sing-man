import assert from 'node:assert/strict'
import test, { after, beforeEach, mock } from 'node:test'
import { profileFailure } from '../src/ui/host.ts'
import { createMockHost } from '../src/preview/mockHost.ts'

// Advance preview delays after the caller has had a chance to abort.
mock.timers.enable({ apis: ['setTimeout', 'Date'], now: Date.now() })
after(() => mock.timers.reset())
const schedule = setTimeout
beforeEach(t => {
  t.mock.method(globalThis, 'setTimeout', (callback, ms, ...args) => {
    const timer = schedule(callback, ms, ...args)
    queueMicrotask(() => mock.timers.tick(ms))
    return timer
  })
})

const signal = new AbortController().signal
const activeTime = snapshot => snapshot.profiles.find(p => p.id === snapshot.activeProfileId).updatedAt

test('the OpenWrt fixture updates and previews each profile', async () => {
  const client = createMockHost('openwrt', 'update-failure')
  const before = await client.read(signal)
  assert.equal(before.status, 'running')
  assert(before.canManageProfiles)
  assert.equal(before.source, undefined)
  const failed = await client.execute({ kind: 'update' }, signal)
  assert.equal(activeTime(failed), activeTime(before))
  assert.equal(failed.notice.intent, 'error')
  const updated = await client.execute({ kind: 'update' }, signal)
  assert.notEqual(activeTime(updated), activeTime(before))
  assert.equal(updated.status, 'running')
  assert.equal(JSON.parse((await client.readConfiguration(before.activeProfileId, signal, true)).content).inbounds[0].type, 'tun')
  const selected = await client.execute({ kind: 'selectProfile', id: 'Travel' }, signal)
  assert.equal(selected.activeProfileId, 'Travel')
  assert.equal(JSON.parse((await client.readConfiguration('Travel', signal, true)).content).inbounds[0].type, 'mixed')
  const reselected = await client.execute({ kind: 'selectProfile', id: before.activeProfileId }, signal)
  assert.equal(activeTime(reselected), activeTime(updated))
})

test('profile management uses stable IDs and tracks which file was downloaded', async () => {
  const client = createMockHost('profiles', 'standby')
  const created = await client.execute({ kind: 'saveProfile', source: 'subscription', id: null, name: 'New', address: 'https://example.net/new.json' }, signal)
  const { id } = created.profiles.find(profile => profile.name === 'New')
  assert.ok(await client.readConfiguration(id, signal))
  const selected = await client.execute({ kind: 'selectProfile', id }, signal)
  assert.equal(selected.status, 'standby')
  await client.execute({ kind: 'update' }, signal)
  const renamed = await client.execute({ kind: 'saveProfile', source: 'subscription', id, name: 'Renamed', address: 'https://example.net/renamed.json' }, signal)
  assert.equal(renamed.activeProfileId, id)
  assert.equal(renamed.profiles.find(p => p.id === id).name, 'Renamed')
  const running = await client.execute({ kind: 'start' }, signal)
  assert.equal(running.status, 'running')
  await assert.rejects(client.execute({ kind: 'removeProfile', id }, signal))
  await client.execute({ kind: 'stop' }, signal)
  const removed = await client.execute({ kind: 'removeProfile', id }, signal)
  assert.equal(removed.activeProfileId, null)
  assert.equal(removed.status, 'configMissing')
  assert(removed.profiles.some(profile => profile.id === 'Home'))
  assert.equal(await client.readConfiguration(id, signal), null)
})

test('an aborted mock command does not change the service', async () => {
  const client = createMockHost('openwrt', 'standby')
  const controller = new AbortController()
  const pending = client.execute({ kind: 'start' }, controller.signal)
  controller.abort()
  await assert.rejects(pending, { name: 'AbortError' })
  assert.equal((await client.read(signal)).status, 'stopped')
})

test('local files and node subscriptions can be managed without switching', async () => {
  const client = createMockHost('openwrt', 'running')
  const before = await client.read(signal)
  const content = '{ "outbounds": [] }'
  const local = await client.execute({ kind: 'saveProfile', source: 'local', id: null, name: 'Home', address: '', content }, signal)
  const id = local.profiles.at(-1).id
  const file = await client.readConfiguration(id, signal)
  assert.equal(file.content, content)
  assert.ok(file.revision)
  const stale = await client.execute({kind: 'saveProfile', id, name: 'Home', source: 'local', content: '{}', expectedRevision: 'stale'}, signal)
  assert.equal(profileFailure(stale.notice.message.text), 'Configuration changed on the device')
  assert.equal((await client.readConfiguration(id, signal)).content, content)
  await assert.rejects(client.execute({ kind: 'update', id }, signal))
  const nodes = await client.execute({ kind: 'saveProfile', source: 'nodes', id, name: 'Home', address: 'https://example.org/sub' }, signal)
  assert.equal(nodes.profiles.at(-1).source, 'nodes')
  const updated = await client.execute({ kind: 'update', id }, signal)
  assert.equal(activeTime(updated), activeTime(before))
  assert.equal(updated.activeProfileId, before.activeProfileId)
  await client.execute({ kind: 'removeProfile', id }, signal)
})

test('profile diagnostics map to short messages without credentials', () => {
  assert.equal(profileFailure('sing-box configuration check failed'), 'Invalid configuration')
  assert.equal(profileFailure('sing-box rejected the configuration: example key'), 'Invalid configuration')
  assert.equal(profileFailure('could not download the configuration: subscription contains no usable nodes'), 'No usable nodes')
  assert.equal(profileFailure('could not download the subscription https://example.org/secret'), 'Could not download configuration')
  assert.equal(profileFailure('other diagnostic', 'profileMissing'), 'Profile no longer exists')
  assert.equal(profileFailure('other diagnostic'), undefined)
})
