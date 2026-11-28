import assert from 'node:assert/strict'
import test from 'node:test'
import { createMockHost } from '../src/preview/mockHost.ts'

const signal = new AbortController().signal

test('the web host reads the downloaded file and restores the previous configuration', async () => {
  const client = createMockHost('web', 'update-failure')
  const before = await client.read(signal)
  assert.equal(before.status, 'running')
  const failed = await client.execute({ kind: 'update' }, signal)
  assert.equal(failed.updatedAt, before.updatedAt)
  assert.equal(failed.notice.intent, 'error')
  const updated = await client.execute({ kind: 'update' }, signal)
  assert.equal(updated.canRestoreConfiguration, true)
  assert.equal((await client.readConfiguration(null, signal)).filename, 'router.json')
  const restored = await client.execute({ kind: 'restore' }, signal)
  assert.equal(restored.updatedAt, before.updatedAt)
  assert.equal(restored.status, 'running')
})

test('desktop profile management uses stable IDs and tracks which file was downloaded', async () => {
  const client = createMockHost('desktop', 'standby')
  const created = await client.execute({ kind: 'saveProfile', id: null, name: 'New', address: 'https://example.net/new.json' }, signal)
  const { id } = created.profiles.find(profile => profile.name === 'New')
  assert.equal(await client.readConfiguration(id, signal), null)
  const selected = await client.execute({ kind: 'selectProfile', id }, signal)
  assert.equal(selected.status, 'configMissing')
  await client.execute({ kind: 'update' }, signal)
  const renamed = await client.execute({ kind: 'saveProfile', id, name: 'Renamed', address: 'https://example.net/renamed.json' }, signal)
  assert.equal(renamed.activeProfileId, id)
  assert.equal((await client.readConfiguration(id, signal)).filename, 'renamed.json')
  const removed = await client.execute({ kind: 'removeProfile', id }, signal)
  assert.equal(removed.activeProfileId, 'Home')
  assert.equal(await client.readConfiguration(id, signal), null)
})

test('an aborted mock command does not change the service', async () => {
  const client = createMockHost('web', 'standby')
  const controller = new AbortController()
  const pending = client.execute({ kind: 'start' }, controller.signal)
  controller.abort()
  await assert.rejects(pending, { name: 'AbortError' })
  assert.equal((await client.read(signal)).status, 'stopped')
})
