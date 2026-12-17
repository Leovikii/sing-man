import assert from 'node:assert/strict'
import test from 'node:test'
import { powerActionState, serviceStatusContent, serviceStatusLabel, settingsActivity, updateLocksActions } from '../src/ui/serviceStatus.ts'

test('an interrupted core can restart and offers logs without reporting a failed start', () => {
  const status = { state: 'stopped', issue: 'coreExited' }
  assert.equal(serviceStatusLabel(status), 'Core exited')
  assert.equal(serviceStatusContent(status).offerLogs, true)
  assert.equal(powerActionState('coreExited', false, false).powerBusy, false)
  assert.equal(serviceStatusLabel({ ...status, issue: 'startFailed' }), 'Start failed')
})

test('only the submitting section gets busy styling', () => {
  assert.equal(settingsActivity(null), undefined)
  for (const value of ['tun', 'proxy', 'mixed']) assert.equal(settingsActivity({ kind: 'mode', value }), 'service')
  for (const value of ['config', 'all']) assert.equal(settingsActivity({ kind: 'mode', value }), 'ports')
  for (const kind of ['start', 'stop', 'restart']) assert.equal(settingsActivity({ kind }), 'service')
  assert.equal(settingsActivity({ kind: 'update' }), 'profile')
  assert.equal(settingsActivity({ kind: 'setLogLevel' }), 'overrides')
  assert.equal(settingsActivity({ kind: 'setAccelerate' }), 'general')
  assert.equal(settingsActivity({ kind: 'checkUpdate' }), 'versions')
})

test('the Windows kernel service error directs the user to repair the installation', () => {
  const status = { state: 'stopped', issue: 'kernelServiceUnavailable' }
  assert.equal(serviceStatusLabel(status), 'Kernel service unavailable')
  assert.equal(serviceStatusContent(status).description, 'Run the Sing Man installer to repair the kernel service.')
  assert.equal(serviceStatusContent({ state: 'stopped' }).title, 'Ready to start')
})

test('non-startable power states are disabled even when no action is pending', () => {
  for (const status of ['recoveryFailed', 'coreMissing', 'configMissing', 'kernelServiceUnavailable']) {
    assert.deepEqual(powerActionState(status, false, false), { canStart: false, powerBusy: true })
  }
  assert.equal(powerActionState('running', false, false).powerBusy, false)
  assert.equal(powerActionState('stopped', true, true).powerBusy, false)
  assert.equal(powerActionState('stopped', true, false).powerBusy, true)
})

test('both asynchronous update phases lock competing update controls', () => {
  assert.equal(updateLocksActions('checking'), true)
  assert.equal(updateLocksActions('updating'), true)
  assert.equal(updateLocksActions('available'), false)
  assert.equal(updateLocksActions('installError'), false)
})
