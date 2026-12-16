import assert from 'node:assert/strict'
import test from 'node:test'
import { previewConfiguration } from '../src/preview/configurations.ts'
import { configAddress, createPreview, finishOperation } from '../src/preview/model.ts'
import { hostMessage } from '../src/ui/host.ts'
import { uiText } from '../src/ui/text.ts'

const time = '09:42:10'

test('a simulated startup failure preserves the stopped layout and can be retried', () => {
  const initial = createPreview('profiles', 'start-failure')
  const failed = finishOperation(initial, { kind: 'start' }, time)
  assert.equal(failed.status, 'error')
  assert.equal(failed.notice.intent, 'error')
  assert.equal(failed.mode, 'tun')
  assert.equal(finishOperation(failed, { kind: 'start' }, time).status, 'running')
})

test('a failed update preserves the service, port mode and previous timestamp', () => {
  const running = createPreview('openwrt', 'update-failure')
  const allPorts = finishOperation(running, { kind: 'mode', value: 'all' }, time)
  const failed = finishOperation(allPorts, { kind: 'update' }, time)
  assert.equal(failed.updated, running.updated)
  assert.equal(failed.status, 'running')
  assert.equal(failed.mode, 'all')
  assert.equal(failed.notice.intent, 'error')
  const retried = finishOperation(failed, { kind: 'update' }, time)
  assert.equal(retried.updated, true)
  assert.equal(retried.notice, null)
  assert.equal(retried.mode, 'all')
})

test('all three port modes can be selected while preserving a stopped service', () => {
  let model = createPreview('openwrt', 'standby')
  for (const [value, label] of [['common', '常用端口'], ['all', '全部端口'], ['config', '按配置']]) {
    model = finishOperation(model, { kind: 'mode', value }, time)
    assert.equal(model.mode, value)
    assert.equal(model.status, 'stopped')
    assert.equal(hostMessage({ key: model.notice.message }, uiText['zh-Hans']), `已切换为${label}`)
  }
})

test('the same activity and error are rendered in the selected language', () => {
  const model = finishOperation(createPreview('openwrt', 'update-failure'), { kind: 'update' }, time)
  assert.equal(hostMessage({ key: model.notice.message }, uiText['zh-Hans']), '配置校验失败，继续使用当前配置。')
  assert.match(hostMessage({ key: model.logs.at(-1).message }, uiText.en), /^Configuration validation failed/)
  assert.equal(hostMessage({ text: 'sing-box detail' }, uiText['zh-Hans']), 'sing-box detail')
})

test('configuration preview uses the selected profile and platform sample', () => {
  const home = previewConfiguration('profiles', 'Home')
  const travel = previewConfiguration('profiles', 'Travel')
  const router = previewConfiguration('openwrt', 'Home')
  assert.notEqual(JSON.parse(home.content).inbounds[0].listen_port, JSON.parse(travel.content).inbounds[0].listen_port)
  assert.equal(JSON.parse(router.content).inbounds[0].type, 'tun')
  assert.deepEqual(Object.keys(router), ['content'])
})

test('configuration input only accepts HTTPS addresses without embedded credentials', () => {
  for (const address of ['http://example.net/config.json', 'https://user:secret@example.net/', 'not a URL', 'https:example.net', 'https://example.net/#secret', 'https://example.net/' + 'a'.repeat(4096)]) {
    assert.equal(configAddress(address), null)
  }
  assert.equal(configAddress('  https://example.net/config.json?token=demo  ').hostname, 'example.net')
})
