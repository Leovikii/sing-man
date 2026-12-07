import assert from 'node:assert/strict'
import test from 'node:test'
import { powerActionState, serviceStatusContent, serviceStatusLabel, updateLocksActions } from '../src/ui/serviceStatus.ts'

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
