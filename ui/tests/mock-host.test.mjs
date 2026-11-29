import assert from 'node:assert/strict'
import test from 'node:test'
import { createMockHost } from '../src/preview/mockHost.ts'

const signal = new AbortController().signal

test('the OpenWrt fixture updates and previews each profile', async () => {
  const client = createMockHost('openwrt', 'update-failure')
  const before = await client.read(signal)
  assert.equal(before.status, 'running')
  assert(before.canManageProfiles)
  assert.equal(before.source, undefined)
  const failed = await client.execute({ kind: 'update' }, signal)
  assert.equal(failed.updatedAt, before.updatedAt)
  assert.equal(failed.notice.intent, 'error')
  const updated = await client.execute({ kind: 'update' }, signal)
  assert.notEqual(updated.updatedAt, before.updatedAt)
  assert.equal(updated.status, 'running')
  assert.equal((await client.readConfiguration(before.activeProfileId, signal)).filename, 'home.json')
  const selected = await client.execute({ kind: 'selectProfile', id: 'Travel' }, signal)
  assert.equal(selected.activeProfileId, 'Travel')
  assert.equal((await client.readConfiguration('Travel', signal)).filename, 'travel.json')
  const reselected = await client.execute({ kind: 'selectProfile', id: before.activeProfileId }, signal)
  assert.equal(reselected.updatedAt, updated.updatedAt)
})

test('profile management uses stable IDs and tracks which file was downloaded', async () => {
  const client = createMockHost('profiles', 'standby')
  const created = await client.execute({ kind: 'saveProfile', id: null, name: 'New', address: 'https://example.net/new.json' }, signal)
  const { id } = created.profiles.find(profile => profile.name === 'New')
  assert.equal(await client.readConfiguration(id, signal), null)
  const selected = await client.execute({ kind: 'selectProfile', id }, signal)
  assert.equal(selected.status, 'configMissing')
  await client.execute({ kind: 'update' }, signal)
  const renamed = await client.execute({ kind: 'saveProfile', id, name: 'Renamed', address: 'https://example.net/renamed.json' }, signal)
  assert.equal(renamed.activeProfileId, id)
  assert.equal((await client.readConfiguration(id, signal)).filename, 'renamed.json')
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
