import assert from 'node:assert/strict'
import test from 'node:test'
import { serviceStatusContent, serviceStatusLabel } from '../src/ui/serviceStatus.ts'

test('the Windows kernel service error directs the user to repair the installation', () => {
  const status = { state: 'stopped', issue: 'kernelServiceUnavailable' }
  assert.equal(serviceStatusLabel(status), 'Kernel service unavailable')
  assert.equal(serviceStatusContent(status).description, 'Run the Sing Man installer to repair the kernel service.')
  assert.equal(serviceStatusContent({ state: 'stopped' }).title, 'Ready to start')
})
