const assert = require('node:assert/strict')
const fs = require('node:fs/promises')
const http = require('node:http')
const path = require('node:path')
const { chromium } = require('playwright-core')

function reportError(error) {
  console.error(error)
  process.exitCode = 1
}

async function serveAsset(route, file) {
  if (route.request().resourceType() === 'eventsource') return route.fulfill({ status: 204 })
  const contentType = { '.js': 'text/javascript', '.css': 'text/css' }[path.extname(file)]
  if (contentType && require('node:fs').existsSync(file + '.gz')) {
    const body = require('node:zlib').gunzipSync(await fs.readFile(file + '.gz'))
    return route.fulfill({ contentType, body })
  }
  return route.fulfill({ path: file })
}

async function checkFirstSetup(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', reducedMotion: 'reduce' })
  page.on('pageerror', reportError)
  await page.goto(origin)
  const name = page.getByRole('textbox', { name: 'Administrator username' })
  const password = page.getByLabel('Admin password', { exact: true })
  const confirmation = page.getByLabel('Confirm password', { exact: true })
  const create = page.getByRole('button', { name: 'Create account' })
  await create.waitFor()
  assert.equal(await page.getByRole('checkbox').count(), 0)
  assert.equal(await name.getAttribute('autocomplete'), 'username')
  assert.equal(await password.getAttribute('autocomplete'), 'new-password')
  await checkFavicon(page)
  assert.equal(await name.evaluate(el => getComputedStyle(el).userSelect), 'text')
  await name.fill('qa-owner')
  await password.fill('qa test password')
  await confirmation.fill('different')
  assert.equal(await create.isDisabled(), true)
  await confirmation.fill('qa test password')
  await create.click()
  const settings = page.getByRole('button', { name: 'Settings', exact: true })
  await settings.waitFor()
  const session = (await page.context().cookies()).find(cookie => cookie.name === 'sing-man-session')
  assert.ok(session.httpOnly && session.sameSite === 'Strict' && Math.abs(session.expires - Date.now() / 1000 - 90 * 86400) < 60)
  assert.equal(await page.locator('.app-shell').evaluate(el => getComputedStyle(el).animationName), 'none')
  await settings.click()
  await page.getByRole('tab', { name: 'App', exact: true }).click()
  const appRow = page.locator('.version-row').first()
  await appRow.getByRole('button', { name: 'Check for updates', exact: true }).waitFor()
  const acceleration = page.getByRole('switch', { name: 'Download acceleration' }).and(page.locator(':enabled'))
  const previous = await acceleration.isChecked()
  assert.equal(previous, true)
  const changed = page.waitForResponse(response => response.url().endsWith('/commands') && response.request().postDataJSON()?.kind === 'setAccelerate')
  await acceleration.press('Space')
  const response = await changed
  assert.equal((await response.json()).settings.accelerate, !previous)
  for (const [index, label] of [[0, 'Dark'], [0, 'Light'], [0, 'System'], [0, 'Dark'], [1, 'Pink'], [1, 'Purple'], [1, 'Blue'], [1, 'Pink'], [2, '简体中文'], [2, 'English']]) {
    const saved = page.waitForResponse(response => response.url().endsWith('/preferences') && response.request().method() === 'PUT')
    await page.getByRole('combobox').nth(index).click()
    await page.getByRole('option', { name: label, exact: true }).click()
    assert.equal((await saved).status(), 200)
    await page.getByRole('listbox').waitFor({ state: 'hidden' })
    assert.equal(await page.getByRole('combobox').nth(index).innerText(), label)
  }
  const preferences = '**/api/v1/preferences'
  await page.route(preferences, route => route.request().method() === 'PUT' ? route.fulfill({ status: 500 }) : route.continue())
  await page.getByRole('combobox').first().click()
  await page.getByRole('option', { name: 'Light' }).click()
  await page.getByText('Could not save appearance settings').waitFor()
  await page.unroute(preferences)
  assert.equal(await page.getByRole('combobox').first().innerText(), 'Dark')
  await page.reload()
  await settings.click()
  await page.getByRole('tab', { name: 'App', exact: true }).click()
  await page.locator('#root [data-theme="dark"][data-color-scheme="pink"]').waitFor()
  assert.equal(await acceleration.isChecked(), !previous)
  await page.getByRole('button', { name: 'Sign out' }).click()
  await page.getByRole('button', { name: 'Sign in', exact: true }).waitFor()
  assert.equal(await password.getAttribute('autocomplete'), 'current-password')
  assert.equal(await page.getByRole('checkbox').count(), 0)
  assert.equal((await page.context().cookies()).some(cookie => cookie.name === 'sing-man-session'), false)
  console.log('PASS first browser setup, favicon, 90-day session, reduced motion and sign out')
  await page.close()
}

async function checkSetupErrors(browser) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.on('pageerror', reportError)
  const root = path.resolve('cmd/cli/assets/dist')
  let setupRequired = true, posts = 0, identityReads = 0
  await page.route('http://sing-man.test/**', async route => {
    const pathname = new URL(route.request().url()).pathname
    if (pathname === '/api/v1/identity') {
      identityReads++
      return route.fulfill({ json: { authenticated: false, setupRequired, platform: 'Debian', version: '0.1.0-test.1' } })
    }
    if (pathname === '/api/v1/setup') {
      posts++
      if (posts === 3) setupRequired = false
      return route.fulfill({ status: [400, 429, 409][posts - 1] })
    }
    if (pathname === '/api/v1/login') {
      setupRequired = true
      return route.fulfill({ status: 409 })
    }
    return serveAsset(route, path.join(root, pathname === '/' ? 'index.html' : pathname.slice(1)))
  })
  await page.goto('http://sing-man.test/')
  const username = page.getByRole('textbox', { name: 'Administrator username' })
  const password = page.getByLabel('Admin password', { exact: true })
  const confirmation = page.getByLabel('Confirm password', { exact: true })
  await username.fill('owner')
  await password.fill('abc')
  await page.getByText('Use at least 4 characters').waitFor()
  await password.fill('correct password')
  await confirmation.fill('different')
  assert.equal(await confirmation.getAttribute('aria-invalid'), 'true')
  const toggle = password.locator('..').getByRole('button', { name: 'Show password' })
  await toggle.press('Enter')
  assert.equal(await password.getAttribute('type'), 'text')
  await password.locator('..').getByRole('button', { name: 'Hide password' }).press('Enter')
  assert.equal(await password.getAttribute('type'), 'password')
  await confirmation.fill('correct password')
  for (let attempt = 0; attempt < 2; attempt++) {
    await confirmation.press('Enter')
    const error = page.getByText('Could not set up credentials. Check the username and password.')
    await error.waitFor()
    assert.equal(await confirmation.evaluate(input => input === document.activeElement), true)
    assert.equal(await password.inputValue(), 'correct password')
    assert.equal(identityReads, 1)
    await confirmation.fill('different')
    await error.waitFor({ state: 'hidden' })
    await confirmation.fill('correct password')
  }
  await confirmation.press('Enter')
  await page.getByRole('button', { name: 'Sign in', exact: true }).waitFor()
  assert.equal(await password.inputValue(), '')
  assert.equal(await confirmation.count(), 0)
  assert.equal(identityReads, 2)
  await password.fill('previous password')
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.getByRole('button', { name: 'Create account', exact: true }).waitFor()
  assert.equal(await password.inputValue(), '')
  assert.equal(await confirmation.count(), 1)
  assert.equal(identityReads, 3)
  await page.close()
  console.log('PASS setup keeps focus on errors and setup/login switch in both directions after a conflict')
}

async function checkSignInLayout(browser) {
  const root = path.resolve('cmd/cli/assets/dist')
  for (const [width, colorScheme, forcedColors] of [[1040, 'light', 'none'], [320, 'dark', 'none'], [320, 'dark', 'active']]) {
    const page = await browser.newPage({ viewport: { width, height: 640 }, locale: 'zh-CN', colorScheme, forcedColors })
    page.on('pageerror', reportError)
    let fail = true, setupRequired = false
    await page.route('http://sing-man.test/**', route => {
      const pathname = new URL(route.request().url()).pathname
      if (pathname === '/api/v1/identity') {
        if (fail) {
          fail = false
          return route.fulfill({ status: 503 })
        }
        return route.fulfill({ json: { authenticated: false, setupRequired, platform: 'Debian', version: '0.1.0-test.1' } })
      }
      return serveAsset(route, path.join(root, pathname === '/' ? 'index.html' : pathname.slice(1)))
    })
    await page.goto('http://sing-man.test/')
    const card = page.getByRole('region', { name: 'Sing Man' })
    await card.getByRole('alert').waitFor()
    const retry = card.getByRole('button', { name: '重试', exact: true })
    await checkSignInCard(card, retry, width, forcedColors)
    await retry.click()
    const submit = card.getByRole('button', { name: '登录', exact: true })
    await submit.waitFor()
    assert.equal(await card.getByRole('button', { name: '显示密码', exact: true }).isVisible(), true)
    await checkSignInCard(card, submit, width, forcedColors)
    setupRequired = true
    await page.reload()
    const setup = page.getByRole('region', { name: '设置管理员账号与密码' })
    const create = setup.getByRole('button', { name: '创建账号', exact: true })
    await create.waitFor()
    await checkSignInCard(setup, create, width, forcedColors)
    await page.close()
  }
  console.log('PASS sign-in card at wide and narrow widths, light/dark/forced colors, localized password control and connection retry')
}

async function checkSignInCard(card, action, width, forcedColors) {
  const [surface, form, button] = await Promise.all([
    card.boundingBox(), card.locator('.server-sign-in-form').boundingBox(), action.boundingBox(),
  ])
  assert.ok(surface.width <= Math.min(380, width))
  assert.ok(Math.abs((surface.x + surface.width / 2) - width / 2) < 1)
  assert.ok(Math.abs(button.width - form.width) < 1)
  if (forcedColors === 'active') {
    assert.equal(await card.evaluate(el => getComputedStyle(el).boxShadow), 'none')
  }
}

async function checkHostRecovery(browser) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.on('pageerror', reportError)
  await page.addInitScript(() => {
    const animate = Element.prototype.animate
    Element.prototype.animate = function (...args) {
      const animation = animate.apply(this, args)
      if (this.matches('.server-signed-in')) window.entryDuration = animation.effect.getTiming().duration
      return animation
    }
  })
  await page.clock.install()
  const snapshot = {
    status: 'stopped', appVersion: '0.1.0', coreVersion: '1.14.7', activeProfileId: 'a',
    profiles: [{ id: 'a', name: 'Home', source: 'subscription', address: 'https://example.test/a' }, { id: 'b', name: 'Local', source: 'local' }],
    logs: [], settings: {}, dashboard: { state: 'disabled' }, canManageProfiles: true,
  }
  let stall = true
  const requests = []
  await page.route('http://sing-man.test/**', route => {
    const url = new URL(route.request().url()).pathname
    const reply = json => route.fulfill({ json })
    if (url.endsWith('/identity')) return reply({ authenticated: true, platform: 'Debian', version: snapshot.appVersion })
    if (url.endsWith('/preferences')) return reply({ themeMode: 'system', colorScheme: 'blue', language: 'en' })
    if (url.endsWith('/snapshot')) {
      if (stall) { requests.push(route); return }
      return reply(snapshot)
    }
    if (url.endsWith('/configuration')) return reply({ revision: 'opened', content: '{}' })
    if (url.endsWith('/commands')) {
      const command = route.request().postDataJSON()
      if (command.kind === 'selectProfile') {
        snapshot.activeProfileId = command.id
        return reply(snapshot)
      }
      if (command.kind === 'saveProfile') return reply({ ...snapshot, notice: { intent: 'error', message: { text: 'configuration changed outside Sing Man' } } })
      const text = command.kind === 'update' ? 'could not download the subscription' : 'service start failed'
      return reply({ ...snapshot, notice: { intent: 'error', message: { text } } })
    }
    return serveAsset(route, path.resolve('cmd/cli/assets/dist', url === '/' ? 'index.html' : url.slice(1)))
  })
  const status = text => page.locator('.service-power-status').filter({ hasText: text }).waitFor()
  const button = name => page.getByRole('button', { name, exact: true })
  const online = () => page.evaluate(() => window.dispatchEvent(new Event('online')))
  const failedRead = async () => {
    await page.clock.fastForward(61000)
    await requests.shift().abort()
    await status('Status unavailable')
    stall = false
    await online()
    await status('Stopped')
  }
  const first = page.waitForRequest('**/snapshot')
  await page.goto('http://sing-man.test/')
  await first
  await failedRead()
  assert.equal(await page.evaluate(() => window.entryDuration), 250)
  stall = true
  const read = page.waitForRequest('**/snapshot')
  await online()
  await read
  await failedRead()
  await button('Control panel').click()
  await button('Update profile').click()
  await button('Retry configuration update').waitFor()
  await page.getByRole('switch', { name: 'sing-box service' }).click()
  await page.locator('.fui-Toast').filter({ hasText: 'The operation failed' }).waitFor()
  await button('Control panel').click()
  assert.doesNotMatch(await page.locator('.service-sheet').innerText(), /Configuration update failed/)
  await page.keyboard.press('Escape')
  await button('Settings').click()
  await page.locator('.profile-card').getByRole('combobox').click()
  await page.getByRole('option', { name: 'Local', exact: true }).click()
  await button('Edit profile').click()
  const editor = page.getByRole('textbox', { name: 'JSON' })
  await editor.fill('{"log":{}}')
  const save = page.waitForRequest(request => request.url().endsWith('/commands') && request.postDataJSON().kind === 'saveProfile')
  await button('Save').click()
  assert.equal((await save).postDataJSON().expectedRevision, 'opened')
  await page.getByText('Configuration changed. Reopen it.').waitFor()
  assert.equal(await editor.inputValue(), '{"log":{}}')
  await page.waitForFunction(() => document.activeElement?.tagName === 'TEXTAREA')
  await page.close()
  console.log('PASS editor conflict preserves draft and focus')
  console.log('PASS queued snapshot failures, recovery and independent command feedback')
}

async function checkWindowsHost(browser) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.on('pageerror', reportError)
  await page.clock.install({ time: new Date(2026, 5, 15, 10) })
  await page.route('http://sing-man.test/**', route => {
    const url = new URL(route.request().url()).pathname
    if (url === '/wails/runtime.js') return route.fulfill({ contentType: 'text/javascript', body: `
      window.revision = 0
      window.reads = 0
      window.acks = []
      window.failRead = true
      window.trayId = 7
      window.hostCalls = []
      window.callbacks = {}
      export const Events = { On(name, fn) {
        window.callbacks[name] = fn
        if (name === 'sing-man:snapshot') window.invalidate = fn
        return () => {}
      }}
      export const Call = { async ByName(method, id, answer) {
        window.hostCalls.push([method.split('.').pop(),id,answer])
        switch (method.split('.').pop()) {
          case 'Preferences': return { themeMode: 'system', colorScheme: 'blue', language: 'en' }
          case 'SetPreferences': case 'SetWindowTheme': case 'SetUWPExemptions':
          case 'Minimize': case 'ResolveClose': case 'AnswerQuit': return {}
          case 'Version': return '0.1.0'
          case 'UWPApps': return [{sid:'1', name:'Mail', exempt:false}]
          case 'AcknowledgeTrayNotice': window.acks.push(id); return
          case 'Execute':
          case 'Snapshot': {
            const command = method.endsWith('Execute')
            if (command && id.kind !== 'retry') {
              if (id.kind === 'mode') window.mode = id.value
              else window.autostart = id.settings.autostart
              window.invalidate({ data: ++window.revision })
            } else {
              window.reads++
              if (window.failRead) { window.failRead = false; throw new Error('temporary read failure') }
            }
            const revision = window.revision
            if (command && id.kind !== 'retry' && !window.autostart) window.invalidate({ data: ++window.revision })
            return { revision, status: window.running ? 'running' : 'stopped', appVersion: '0.1.0', coreVersion: '1.14.7', logs: [], canManageProfiles: true,
              configOverrides: true, mode: window.mode ?? 'proxy', inboundOverride: { editable: true, enabled: true },
              modeControl: { label: 'Connection mode', options: ['proxy','tun','mixed'], requiresInboundOverride: true },
              activeProfileId: 'a', profiles: [{ id:'a', name:'Home', source:'local', updatedAt:window.updatedAt }],
              settings: { closeAction: 'ask', autoConnect: 'smart', autostart: !!window.autostart },
              dashboard: window.running ? { state: 'ready', url: 'http://dashboard.test/' } : { state: 'disabled' },
              trayNotice: { id: window.trayId, intent: 'error', message: { text: window.trayError ?? 'tray failure' } } }
          }
          default: throw new Error("Unknown host method: " + method)
        }
      }}
    ` })
    return serveAsset(route, path.resolve('cmd/gui/frontend/dist', url === '/' ? 'index.html' : url.slice(1)))
  })
  await page.goto('http://sing-man.test/')
  const retry = page.getByRole('button', { name: 'Retry', exact: true })
  await retry.click()
  await page.locator('.fui-Toast').filter({ hasText: 'The operation failed' }).waitFor()
  assert.deepEqual(await page.evaluate(() => window.acks), [7])
  await page.getByRole('button', { name: 'Dismiss error' }).click()
  await page.locator('.fui-Toast').waitFor({ state: 'hidden' })
  const reads = () => page.evaluate(() => window.reads)
  const visibility = hidden => page.evaluate(value => {
    Object.defineProperty(document, 'hidden', { configurable: true, value })
    document.dispatchEvent(new Event('visibilitychange'))
    window.invalidate()
  }, hidden)
  await visibility(true)
  await page.evaluate(() => { window.failRead = true })
  await visibility(false)
  await retry.click()
  await retry.waitFor({ state: 'hidden' })
  const initial = await reads()
  await page.clock.runFor(20000)
  await page.evaluate(() => {
    for (let data = 1; data <= 10; data++) window.invalidate({ data })
    window.revision = 10
  })
  await page.clock.fastForward(100)
  await page.evaluate(() => window.invalidate({ data: 10 }))
  await page.clock.fastForward(170000)
  assert.equal(await reads(), initial + 1)
  await page.clock.fastForward(11000)
  assert.equal(await reads(), initial + 2)
  assert.equal(await page.locator('.fui-Toast').count(), 0)
  await visibility(true)
  await page.clock.fastForward(360000)
  assert.equal(await reads(), initial + 2)
  await page.evaluate(() => { window.trayId++; window.trayError = 'sing-box startup failed: Get "[URL]": EOF' })
  await visibility(false)
  await page.locator('.fui-Toast').filter({ hasText: 'Get "[URL]": EOF' }).waitFor()
  assert.equal(await reads(), initial + 3)
  assert.equal(await page.evaluate(() => window.acks.at(-1)), 8)
  const button = name => page.getByRole('button', { name, exact: true })
  await button('Settings').click()
  await page.getByRole('tab', { name: 'App', exact: true }).click()
  const startup = page.getByRole('switch', { name: 'Run at startup' })
  await startup.click()
  await page.clock.fastForward(100)
  assert.equal(await reads(), initial + 3)
  await startup.click()
  await page.clock.fastForward(100)
  assert.equal(await reads(), initial + 4)
  await page.evaluate(() => { window.failRead = true; window.invalidate() })
  await page.clock.fastForward(100)
  assert.equal(await reads(), initial + 5)
  await page.clock.fastForward(5100)
  assert.equal(await reads(), initial + 6)
  await page.getByRole('tab', { name: 'Configuration' }).click()
  const timestamp = page.locator('.profile-heading time')
  const setTime = value => page.evaluate(value => {
    window.updatedAt = value ?? new Date().toISOString()
    window.invalidate({data: ++window.revision})
  }, value)
  await setTime(null)
  await page.getByText('Just now', {exact:true}).waitFor()
  await page.clock.fastForward(60_000)
  await page.getByText('1m ago', { exact:true }).waitFor()
  await visibility(true)
  await page.clock.fastForward(3_600_000)
  assert.equal(await timestamp.textContent(), '1m ago')
  await visibility(false)
  await page.getByText('1h ago', { exact:true }).waitFor()
  await page.clock.fastForward(23 * 3_600_000)
  await page.getByText(/^06\/15 \d\d:\d\d$/).waitFor()
  await setTime('invalid')
  await timestamp.waitFor({state:'detached'})
  await setTime('2027-01-01T12:00:00')
  await page.getByText('2027/01/01', {exact:true}).waitFor()
  console.log('PASS relative update time, hidden pause, resume, absolute dates and invalid timestamps')
  const mode = page.getByRole('radiogroup', { name: 'Connection mode' })
  await mode.getByRole('radio', { name: 'Virtual network adapter (TUN)', exact: true }).check({ force: true })
  await page.waitForFunction(() => window.mode === 'tun')
  await button('Add profile').click()
  const draft = page.getByRole('textbox').first()
  await draft.fill('Tray draft')
  await page.evaluate(() => window.callbacks['sing-man:window-close-request']())
  await button('Minimize to tray').click()
  await page.getByText('Minimize or quit?', { exact: true }).waitFor({ state: 'detached' })
  await page.waitForFunction(() => window.hostCalls.some(([name, quit]) => name === 'ResolveClose' && quit === false))
  assert.equal(await draft.inputValue(), 'Tray draft')
  await page.evaluate(() => window.callbacks['sing-man:quit-request']({data: 1}))
  await page.getByText('Unsaved changes', { exact: true }).waitFor()
  await page.keyboard.press('Escape')
  assert.equal(await draft.inputValue(), 'Tray draft')
  assert.equal(await button('Discard').evaluate(el => document.activeElement === el), true)
  assert.deepEqual(await page.evaluate(() => window.hostCalls.filter(([name]) => name === 'AnswerQuit').at(-1)), ['AnswerQuit', 1, false])
  await button('Discard').click()
  await page.locator('.configuration-dialog').waitFor({ state: 'detached' })
  await page.getByRole('tab', { name: 'App', exact: true }).click()
  await button('Edit').click()
  const mail = page.getByRole('checkbox', { name: 'Mail' })
  await mail.check({force:true})
  await button('Discard').waitFor()
  await page.evaluate(() => window.callbacks['sing-man:window-close-request']())
  await button('Minimize to tray').click()
  await page.getByText('Minimize or quit?', { exact: true }).waitFor({ state: 'detached' })
  await page.waitForFunction(() => window.hostCalls.filter(([name, quit]) => name === 'ResolveClose' && quit === false).length === 2)
  await page.evaluate(() => window.callbacks['sing-man:quit-request']({data: 1}))
  assert.ok(await mail.isChecked())
  assert.deepEqual(await page.evaluate(() => window.hostCalls.filter(([name]) => name === 'AnswerQuit').at(-1)), ['AnswerQuit', 1, false])
  await button('Discard').click()
  await page.getByRole('dialog').waitFor({state:'hidden'})
  await page.evaluate(() => window.callbacks['sing-man:quit-request']({data: 1}))
  await page.waitForFunction(() => window.hostCalls.some(([name, , allowed]) => name === 'AnswerQuit' && allowed))
  console.log('PASS Windows close intent, tray draft, cancel quit and discard')

  let loads = 0
  await page.route('http://dashboard.test/**', route => {
    loads++
    return route.fulfill({ contentType: 'text/html', body: '<main>Connected</main>' })
  })
  const panel = page.locator('iframe')
  const sleep = value => page.evaluate(data => window.callbacks['sing-man:sleep']({ data }), value)
  await page.evaluate(() => { window.running = true; window.invalidate() })
  await page.clock.fastForward(100)
  await button('Back to dashboard').click()
  await panel.waitFor()
  await page.frameLocator('iframe').getByText('Connected').waitFor()
  await sleep(true)
  await panel.waitFor({ state: 'detached' })
  const idle = await reads()
  await visibility(true)
  await sleep(false)
  await page.clock.fastForward(360000)
  assert.equal(await reads(), idle)
  assert.equal(loads, 1)
  await visibility(false)
  await page.clock.fastForward(100)
  await page.frameLocator('iframe').getByText('Connected').waitFor()
  assert.equal(await reads(), idle + 1)
  await button('Settings').click()
  await visibility(true)
  await panel.waitFor({ state: 'detached' })
  await visibility(false)
  await page.clock.fastForward(100)
  await button('Back to dashboard').waitFor()
  assert.equal(await panel.count(), 0)
  assert.equal(loads, 2)
  await button('Back to dashboard').click()
  await page.frameLocator('iframe').getByText('Connected').waitFor()
  assert.equal(loads, 3)
  await page.keyboard.press('Escape')
  assert.deepEqual(await page.evaluate(() => window.hostCalls.filter(([name]) => name === 'ResolveClose').map(call => call[1])), [false, false])
  assert.equal(await page.evaluate(() => window.hostCalls.some(([name, input]) => name === 'Execute' && input.kind === 'stop')), false)
  console.log('PASS Windows sleep, hidden resume and lazy dashboard reconnect')
  await page.close()
  console.log('PASS Windows tray acknowledgement, deduplication, idle and hidden polling')
}

async function checkVersionRows(browser) {
  const states = {
    idle: ['Check for updates', 'Check for updates'],
    checking: ['Checking…', 'Checking…'],
    latest: ['Latest', 'Latest'],
    available: ['View update 9.9.9', 'Update to 9.9.9'],
    updating: ['Application download', 'Kernel download'],
    success: ['Updated', 'Updated'],
    checkError: ['Retry check', 'Retry check'],
    installError: ['Retry update', 'Retry update'],
  }
  const root = path.resolve('cmd/cli/assets/dist')
  const cases = [...Object.entries(states),
    ['idle', ['Check for updates', 'Download'], true],
    ['installError', ['Retry update', 'Retry download'], true],
    ['updating', states.updating, true],
    ['updating', states.updating, true, 100],
    ['updating', states.updating, false, 100, true],
  ]
  for (const [state, labels, missingKernel, progress = 36, awaitingInstaller] of cases) {
    const page = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: 'en-US' })
    page.on('pageerror', reportError)
    const update = { state, id: 'test-download', version: '9.9.9', progress, notes: '[Fixture release notes](https://example.test/notes)\n\n[Unsafe](javascript:alert(1)) <img src=x onerror=alert(1)>' }
    const snapshot = {
      status: 'stopped', coreVersion: '1.14.7', appVersion: '0.1.0-test.1',
      profiles: [], logs: [], settings: {}, canManageProfiles: true, canRemoveCore: true, dashboard: { state: 'disabled' },
      updates: { app: { ...update, awaitingInstaller }, core: update },
    }
    let grants = 0
    if (state === 'checkError') snapshot.updates.app = { ...update, error: 'No stable release available' }
    if (missingKernel) {
      snapshot.status = 'coreMissing'
      snapshot.coreVersion = null
      snapshot.canRemoveCore = false
      snapshot.updates.core = { ...update, preview: true }
    } else if (state === 'idle') {
      snapshot.updates.core = { ...update, error: 'Old client release notes' }
      snapshot.status = 'running'
      snapshot.ipv6Override = true
      snapshot.logs = Array.from({ length: 150 }, (_, i) => ({ level: 'INFO', time: '', message: { text: 'line ' + i } }))
      snapshot.activeProfileId = 'qa'
      snapshot.profiles = [{ id: 'qa', name: 'QA', source: 'subscription', address: 'https://example.test/qa' }]
      snapshot.dashboard = { state: 'ready', url: '/ui/', managed: true }
      await page.route('http://sing-man-panel.test/**', route => route.fulfill({ contentType: 'text/html', body: '<h1>Panel fixture</h1>' }))
    }
    let checks = 0
    const stop = Promise.withResolvers()
    const download = Promise.withResolvers()
    const start = Promise.withResolvers()
    await page.route('http://sing-man.test/**', async route => {
      const pathname = new URL(route.request().url()).pathname
      if (state === 'installError' && pathname.includes('/changelog-')) return route.abort()
      const replies = {
        '/api/v1/identity': { authenticated: true, platform: 'Debian', version: snapshot.appVersion },
        '/api/v1/snapshot': snapshot,
        '/api/v1/preferences': { themeMode: 'system', colorScheme: 'blue', language: 'en' },
      }
      if (pathname === '/api/v1/commands') {
        const command = route.request().postDataJSON()
        if (command.background) return route.fulfill({ json: { refresh: false } })
        if (state === 'installError' && command.target === 'app' && command.kind === 'checkUpdate') {
          snapshot.updates.app = { ...update, state: 'available', version: '10.0.0' }
          return route.fulfill({ json: snapshot })
        }
        if (command.kind === 'stop') {
          await stop.promise
          snapshot.status = 'stopped'
          snapshot.dashboard = { state: 'disabled' }
        }
        if (command.kind === 'update') await download.promise
        if (command.kind === 'start') {
          await start.promise
          snapshot.status = 'running'
          snapshot.dashboard = { state: 'ready', url: '/ui/', managed: true }
        }
        if (['stop', 'update', 'start'].includes(command.kind)) return route.fulfill({ json: snapshot })
        return route.fulfill({ json: { ...snapshot, notice: { intent: 'success', message: { text: `Fixture notification ${++checks}` } } } })
      }
      if (pathname === '/api/v1/dashboard') {
        assert.equal(route.request().method(), 'POST')
        assert.equal(new URL(route.request().url()).searchParams.get('path'), '/ui/')
        grants++
        return route.fulfill({ json: { url: 'http://sing-man-panel.test/ui/' } })
      }
      if (pathname in replies) return route.fulfill({ json: replies[pathname] })
      return serveAsset(route, path.join(root, pathname === '/' ? 'index.html' : pathname.slice(1)))
    })
    await page.goto('http://sing-man.test/')
    if (missingKernel && state !== 'updating') {
      const label = state === 'installError' ? 'Retry download' : 'Download sing-box'
      await page.getByRole('button', { name: label, exact: true }).waitFor()
    }
    if (state === 'idle' && !missingKernel) {
      await checkFavicon(page)
      const panel = page.locator('iframe[title="sing-box Dashboard"]')
      await panel.contentFrame().getByText('Panel fixture').waitFor()
      const original = await panel.elementHandle()
      await page.locator('.app-provider').evaluate(provider => { provider.dataset.nativeMica = 'windows' })
      await page.getByRole('button', { name: 'Settings', exact: true }).click()
      await page.getByRole('switch', { name: 'IPv6' }).waitFor()
      await page.waitForFunction(() => document.activeElement?.matches('.service-settings-content h3'))
      await page.getByRole('tab', { name: 'Logs', exact: true }).click()
      const log = page.locator('.full-log-content')
      await log.evaluate(el => { el.scrollTop = 147; el.dispatchEvent(new Event('scroll')) })
      await log.evaluate(el => {
        const rect = el.getBoundingClientRect()
        el.setPointerCapture = () => { throw new DOMException('capture unavailable') }
        el.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerId: 87, clientX: rect.right - 4, clientY: rect.top + 5 }))
        delete el.setPointerCapture
        el.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, pointerId: 87, clientY: rect.bottom }))
      })
      assert.equal(await log.evaluate(el => el.scrollTop), 147)
      await page.getByRole('tab', { name: 'App', exact: true }).click()
      await page.getByRole('tab', { name: 'Logs', exact: true }).click()
      assert.equal(await log.evaluate(el => el.scrollTop), 147)
      assert.doesNotMatch(await log.innerText(), /Old client release notes/)
      assert.equal(await log.evaluate(el => getComputedStyle(el).userSelect), 'text')
      for (const selector of ['.sing-man-title', '[role=tab]', '.service-settings-page h2', '.service-settings-actions button']) {
        assert.equal(await page.locator(selector).first().evaluate(el => getComputedStyle(el).userSelect), 'none', selector)
      }
      assert.equal(await page.locator('.service-settings-layer').evaluate(el => getComputedStyle(el).backgroundColor), 'rgba(0, 0, 0, 0)')
      assert.equal(await page.locator('.service-dashboard').evaluate(el => getComputedStyle(el).visibility), 'hidden')
      const exit = await page.getByRole('button', { name: 'Back to dashboard', exact: true }).evaluate(button => new Promise(resolve => {
        const content = document.querySelector('.app-content')
        const settings = content.querySelector('.service-settings-layer')
        const dashboard = content.querySelector('.service-dashboard')
        const visibility = []
        const logs = settings.querySelector('.full-log-content')
        const original = logs.textContent
        let stable = true
        const observer = new MutationObserver(() => {
          if (settings.isConnected) {
            stable &&= logs.textContent === original && logs.scrollTop === 147
            if (settings.inert) visibility.push(getComputedStyle(dashboard).visibility)
          } else {
            observer.disconnect()
            resolve({ during: visibility, after: getComputedStyle(dashboard).visibility, stable })
          }
        })
        observer.observe(content, { attributes: true, childList: true, subtree: true })
        button.click()
      }))
      assert.ok(exit.during.length > 0, 'the settings layer stays mounted during its exit')
      assert.ok(exit.stable, 'logs remain visible at the same offset during exit')
      await page.locator('.ui-scroll-thumb.visible').waitFor({ state: 'detached', timeout: 500 })
      assert.ok(exit.during.every(value => value === 'hidden'), 'the dashboard stays hidden during the exit')
      assert.equal(exit.after, 'visible')
      await page.waitForFunction(() => document.activeElement?.ariaLabel === 'Settings')
      assert.equal(await panel.evaluate((element, before) => element === before, original), true)
      assert.equal(grants, 1)
      console.log('PASS dashboard connects by POST and the iframe survives settings navigation')
      const power = page.getByRole('switch', { name: 'sing-box service' })
      const trigger = page.getByRole('button', { name: 'Control panel', exact: true })
      const controls = page.getByRole('dialog', { name: 'Control panel' })
      // Role queries can miss a flyout left on screen with inert or aria-hidden.
      const flyout = page.locator('.service-sheet-flyout')
      // Wide flyouts have no exit animation. A collapsed trigger must not leave
      // a surface behind, even if the motion completion callback hasn't run.
      await trigger.evaluate(button => {
        new MutationObserver(() => {
          if (button.getAttribute('aria-expanded') === 'false' && document.querySelector('.service-sheet-flyout')) {
            window.staleFlyout = true
          }
        }).observe(button, { attributes: true, attributeFilter: ['aria-expanded'] })
      })
      const expectClosed = async () => {
        await flyout.waitFor({ state: 'detached' })
        // A modal may already have hidden the trigger from accessibility queries.
        assert.equal(await page.locator('button[aria-label="Control panel"]').getAttribute('aria-expanded'), 'false')
        assert.equal(await page.evaluate(() => Boolean(window.staleFlyout)), false, 'flyout outlived its open state')
      }
      const checkProfileDialog = async (name, action) => {
        await trigger.click()
        await controls.getByRole('button', { name, exact: true }).click()
        await expectClosed()
        const dialog = page.locator('.configuration-dialog-' + action)
        await dialog.getByRole('button', { name: 'Cancel' }).click()
        await dialog.waitFor({ state: 'detached' })
      }
      const toggleDuringCommand = async () => {
        await trigger.click()
        await controls.waitFor()
        await trigger.click()
        await expectClosed()
      }
      await power.click()
      await toggleDuringCommand()
      stop.resolve()
      await panel.waitFor({ state: 'detached' })
      await trigger.click()
      await controls.getByRole('button', { name: 'Update profile' }).click()
      await trigger.click()
      await expectClosed()
      await trigger.click()
      await controls.waitFor()
      await page.keyboard.press('Escape')
      await expectClosed()
      download.resolve()
      await checkProfileDialog('Delete profile', 'delete')
      await trigger.click()
      await power.click()
      await expectClosed()
      await toggleDuringCommand()
      await trigger.click()
      await controls.waitFor()
      await page.getByRole('tooltip', { name: 'Control panel' }).waitFor()
      start.resolve()
      await panel.contentFrame().getByText('Panel fixture').waitFor()
      await page.keyboard.press('Escape')
      await expectClosed()
      assert.equal(await trigger.evaluate(el => el === document.activeElement), true)
      await trigger.click()
      await controls.waitFor()
      await trigger.click()
      await expectClosed()
      await trigger.click()
      await controls.waitFor()
      await panel.contentFrame().getByText('Panel fixture').click()
      await expectClosed()
      await checkProfileDialog('Add profile', 'add')
      await checkProfileDialog('Edit profile', 'edit')
      console.log('PASS control panel dismisses after stop, profile update and start')
    }
    if (state === 'available') {
      const later = page.getByRole('button', { name: 'Later', exact: true })
      const releaseNotes = page.getByRole('link', { name: 'Fixture release notes', exact: true })
      await releaseNotes.waitFor()
      assert.equal(await releaseNotes.evaluate(el => getComputedStyle(el).userSelect), 'text')
      assert.equal(await releaseNotes.getAttribute('target'), '_blank')
      assert.equal(await releaseNotes.getAttribute('rel'), 'noopener noreferrer')
      assert.equal(await page.locator('.markdown-body a').count(), 1)
      assert.equal(await page.locator('.markdown-body img, .markdown-body [onerror]').count(), 0)
      await later.click()
    }
    await page.getByRole('button', { name: 'Settings', exact: true }).click()
    if (state === 'available') await page.locator('[role=tab][aria-selected=true]').filter({ hasText: 'Config' }).waitFor()
    await page.getByRole('tab', { name: 'App', exact: true }).click()
    const rows = page.locator('.version-row')
    await rows.first().waitFor()
    assert.equal(await rows.count(), 2, state)
    for (let i = 0; i < 2; i++) {
      const row = rows.nth(i)
      if (state === 'checkError') assert.equal(await row.locator('.version-announcement').textContent(), i ? 'Update check failed' : 'No stable release available')
      assert.equal(await row.locator('.version-details > span:not(.version-announcement):not([hidden])').count(), 0, state)
      if (!i && awaitingInstaller) {
        assert.equal(await row.locator('.version-action').getByRole('status').textContent(), 'Waiting for installer')
        assert.equal(await row.locator('.version-action').getByRole('button').count(), 0)
        continue
      }
      const label = state === 'updating' ? await row.getByRole('progressbar').getAttribute('aria-label') : await row.getByRole('button', { name: labels[i], exact: true }).textContent()
      assert.equal(label, labels[i], state)
      if (state === 'updating') {
        assert.equal(await row.getByRole('status').filter({ hasText: progress === 100 ? 'Installing…' : `${progress}%` }).count(), 1)
        const cancel = row.getByRole('button', { name: 'Cancel download' })
        // Both rows hide cancellation while the preceding command is pending.
        if (progress < 100) await cancel.waitFor()
        assert.equal(await cancel.count(), progress === 100 ? 0 : 1)
        if (progress < 100) {
          const sent = page.waitForRequest(r => r.url().endsWith('/commands') && r.postDataJSON()?.kind === 'cancelDownload')
          await cancel.click()
          assert.deepEqual((await sent).postDataJSON(), { kind: 'cancelDownload', target: i ? 'core' : 'app', id: 'test-download' })
        }
      }
    }
    if (state === 'checkError') {
      const log = page.locator('.full-log-content')
      await page.getByRole('tab', { name: 'Logs', exact: true }).click()
      await log.filter({ hasText: 'No stable release available' }).waitFor()
      await page.getByRole('button', { name: 'Clear', exact: true }).click()
      await log.filter({ hasText: 'No logs available.' }).waitFor()
      await page.getByRole('tab', { name: 'App', exact: true }).click()
      await rows.first().getByRole('button', { name: 'Retry check' }).click()
      await page.locator('.fui-Toast').getByRole('button', { name: 'View logs' }).click()
      await log.filter({ hasText: 'No stable release available' }).waitFor()
    }
    if (state === 'installError' && !missingKernel) {
      const nextCommand = () => page.waitForRequest(request => new URL(request.url()).pathname === '/api/v1/commands' && !request.postDataJSON().background)
      const retry = nextCommand()
      await rows.first().getByRole('button', { name: 'Retry update' }).click()
      assert.deepEqual((await retry).postDataJSON(), { kind: 'checkUpdate', target: 'app' })
      await page.getByRole('dialog', { name: 'Update Sing Man' }).getByText(/10\.0\.0/).waitFor()
      await page.getByRole('region', { name: 'Release notes' }).getByText(/Fixture release notes/).waitFor()
      const approved = nextCommand()
      await page.getByRole('button', { name: 'Update now' }).click()
      assert.deepEqual((await approved).postDataJSON(), { kind: 'installUpdate', target: 'app', expectedVersion: '10.0.0' })
    } else if (missingKernel) {
      const actions = page.getByRole('tabpanel').getByRole('button', { name: /^(Download|Download sing-box|Retry download)$/ })
      assert.equal(await actions.count(), state === 'updating' ? 0 : 1)
      if (state !== 'updating') {
        const command = page.waitForRequest(request => new URL(request.url()).pathname === '/api/v1/commands' &&
          request.postDataJSON()?.kind === 'installUpdate')
        await actions.click()
        assert.deepEqual((await command).postDataJSON(), { kind: 'installUpdate', target: 'core', corePreview: true })
      }
    } else if (state === 'idle') {
      await page.getByRole('button', { name: 'Check for updates', exact: true }).first().click()
      const first = page.getByText('Fixture notification 1', { exact: true })
      await first.waitFor()
      await first.waitFor({ state: 'hidden', timeout: 6000 })
      await page.getByRole('button', { name: 'Check for updates', exact: true }).first().click()
      await page.getByText('Fixture notification 2', { exact: true }).waitFor()
      console.log('PASS a second notification after the first dismissed itself')
      const uninstall = page.getByRole('button', { name: 'Uninstall sing-box', exact: true })
      await uninstall.click()
      const dialog = page.getByRole('dialog', { name: 'Uninstall sing-box?' })
      const cancel = dialog.getByRole('button', { name: 'Cancel', exact: true })
      const control = await cancel.elementHandle()
      await page.waitForFunction(element => document.activeElement === element, control)
      await cancel.click()
      await dialog.waitFor({ state: 'hidden' })
      const trigger = await uninstall.elementHandle()
      await page.waitForFunction(element => document.activeElement === element, trigger)
      console.log('PASS destructive dialog starts on Cancel and restores trigger focus')
    }
    await page.close()
  }
  console.log('PASS program and kernel version rows across all eight update states')
  console.log('PASS missing kernel shows one settings action or progress only')
}

async function checkFavicon(page) {
  const [status, body] = await page.locator('link[rel="icon"]').evaluate(async link => {
    const reply = await fetch(link.href)
    return [reply.status, await reply.text()]
  })
  assert.equal(status, 200)
  assert.match(body, /<svg\b/)
}

async function checkProfiles(page) {
  page.setDefaultTimeout(6000)
  const button = name => page.getByRole('button', { name, exact: true })
  const card = page.locator('.profile-card')
  await card.getByRole('combobox').click()
  await page.getByRole('option', { name: 'Travel', exact: true }).click()
  await button('Preview configuration').click()
  const dialog = page.locator('.configuration-dialog')
  const preview = dialog.locator('textarea:visible')
  assert.ok(await preview.evaluate(el => el.readOnly && JSON.parse(el.value)))
  await dialog.getByRole('tab', { name: 'Edit' }).click()
  const source = page.getByRole('combobox', { name: 'Source' })
  const choose = async label => {
    await source.click()
    await page.getByRole('option', { name: label, exact: true }).click()
  }
  const url = page.getByLabel('Subscription URL')
  const initial = await url.inputValue()
  await choose('Remote nodes')
  await url.fill('https://example.test/nodes')
  await choose('Local configuration')
  await page.getByRole('textbox', { name: 'JSON' }).fill('{"log":{}}')
  await choose('Remote configuration')
  assert.equal(await url.inputValue(), initial)
  await choose('Remote nodes')
  assert.equal(await url.inputValue(), 'https://example.test/nodes')
  await choose('Local configuration')
  const json = page.getByRole('textbox', { name: 'JSON' })
  assert.equal(await json.inputValue(), '{"log":{}}')
  await json.focus()
  await page.keyboard.press('Escape')
  await dialog.getByText('Unsaved changes', { exact: true }).waitFor()
  await page.mouse.click(4, 4)
  assert.equal(await page.getByRole('dialog').count(), 1)
  assert.equal(await json.inputValue(), '{"log":{}}')
  await json.fill('{')
  await button('Save').click()
  await page.getByText('Choose a valid JSON configuration up to 4 MiB').waitFor()
  await json.fill('{"log":{}}')
  await button('Save').click()
  await dialog.waitFor({ state: 'detached' })
  assert.equal(await card.getByRole('button', { name: 'Update profile' }).count(), 0)
  await button('Edit profile').click()
  await json.fill('{}')
  await dialog.getByRole('button', { name: 'Discard', exact: true }).click()
  await dialog.waitFor({ state: 'detached' })
  await button('Delete profile').click()
  await button('Delete').click()
  await dialog.waitFor({ state: 'detached' })
  await card.getByRole('combobox').click()
  assert.equal(await page.getByRole('option', { name: 'Travel', exact: true }).count(), 0)
  await page.keyboard.press('Escape')
  console.log('PASS direct selection, shared preview, drafts, invalid JSON, save, discard and delete')
}

async function main() {
  if (process.argv[2]) {
    const browser = await chromium.launch({ channel: process.platform === 'win32' ? 'msedge' : process.env.CI ? 'chrome' : 'chromium', headless: true })
    try { await checkFirstSetup(browser, process.argv[2]) }
    finally { await browser.close() }
    return
  }
  const dist = path.resolve('ui/dist')
  const server = http.createServer(async (req, res) => {
    try {
      const name = req.url === '/' ? 'index.html' : req.url.slice(1)
      const kind = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html' }[path.extname(name)]
      res.writeHead(200, { 'Content-Type': kind ?? 'application/octet-stream' })
      res.end(await fs.readFile(path.join(dist, name)))
    } catch { res.end() }
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  let browser
  try {
    browser = await chromium.launch({ channel: process.platform === 'win32' ? 'msedge' : 'chromium', headless: true })
    const page = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: 'en-US' })
    page.on('pageerror', reportError)
    await page.goto(`http://127.0.0.1:${server.address().port}/`)
    await checkFavicon(page)
    const panel = page.getByRole('button', { name: 'Control panel', exact: true })
    await panel.click()
    const dialog = page.getByRole('dialog', { name: 'Control panel' })
    await dialog.waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Settings', exact: true }).count(), 0)
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
    await page.getByRole('button', { name: 'Settings', exact: true }).click()
    await page.getByRole('tab', { name: 'Configuration', exact: true }).waitFor()
    await checkProfiles(page)
    await page.setViewportSize({ width: 320, height: 350 })
    await panel.waitFor()
    await page.getByRole('button', { name: 'Settings', exact: true }).waitFor()
    await page.setViewportSize({ width: 164, height: 350 })
    const more = page.getByRole('button', { name: 'More actions', exact: true })
    await more.click()
    const menuSettings = page.getByRole('menuitem', { name: 'Settings', exact: true })
    assert.equal(await menuSettings.isVisible(), true)
    assert.equal(await menuSettings.evaluate(el => getComputedStyle(el).userSelect), 'none')
    await page.getByRole('menuitem', { name: 'Control panel', exact: true }).click()
    await dialog.waitFor()
    await dialog.getByRole('button', { name: 'Close service controls' }).click()
    await dialog.waitFor({ state: 'hidden' })
    await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === 'More actions')
    assert.equal(await page.getByRole('switch', { name: 'sing-box service' }).isVisible(), true)
    assert.equal(await page.getByRole('button', { name: 'Restart', exact: true }).isVisible(), true)
    await page.setViewportSize({ width: 320, height: 350 })
    await panel.waitFor()
    await page.getByRole('button', { name: 'Settings', exact: true }).waitFor()
    console.log('PASS standalone toolbar controls at 1040 and 320 px, overflow at 164 px, and keyboard focus return')
    await page.close()
    const desktop = await browser.newPage()
    desktop.on('pageerror', reportError)
    const guiDist = path.resolve('cmd/gui/frontend/dist')
    await desktop.route('http://sing-man-gui.test/**', route => {
      const pathname = new URL(route.request().url()).pathname
      if (route.request().resourceType() === 'script') return route.abort()
      return serveAsset(route, path.join(guiDist, pathname === '/' ? 'index.html' : pathname.slice(1)))
    })
    await desktop.goto('http://sing-man-gui.test/')
    await checkFavicon(desktop)
    await desktop.close()

    for (const labels of [
      { locale: 'en-US', settings: 'Settings', override: 'Config override', ports: 'Proxy all ports' },
      { locale: 'zh-CN', settings: '设置', override: '配置覆盖', ports: '代理所有端口' },
    ]) {
      const settingsPage = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: labels.locale })
      settingsPage.on('pageerror', reportError)
      await settingsPage.goto(`http://127.0.0.1:${server.address().port}/`)
      await settingsPage.getByRole('button', { name: labels.settings, exact: true }).click()
      const toggle = settingsPage.getByRole('switch', { name: labels.override, exact: true })
      await toggle.waitFor()
      await toggle.press('Space')
      await settingsPage.getByRole('switch', { name: labels.ports, exact: true }).waitFor({ state: 'hidden' })
      assert.equal(await toggle.evaluate(element => element === document.activeElement), true)
      for (const [width, height] of [[1040, 720], [641, 480], [640, 480], [400, 480], [320, 350]]) {
        await settingsPage.setViewportSize({ width, height })
        for (const size of [100, 150]) {
          await settingsPage.evaluate(value => { document.documentElement.style.fontSize = `${value}%` }, size)
          const layout = await toggle.evaluate(element => {
            const heading = element.closest('.settings-section-heading')
            const title = heading.querySelector('h2 span')
            const track = heading.querySelector('.fui-Switch__indicator')
            const range = document.createRange()
            range.selectNodeContents(title)
            return {
              titleLines: range.getClientRects().length,
              switchWidth: element.getBoundingClientRect().width,
              trackWidth: track.getBoundingClientRect().width,
              rightGap: heading.getBoundingClientRect().right - element.getBoundingClientRect().right,
              showsTarget: heading.parentElement.querySelector('.configuration-meta')?.textContent.includes('Home'),
            }
          })
          assert.equal(layout.titleLines, 1, `${labels.locale} at ${width}px, ${size}%`)
          assert.ok(layout.switchWidth >= 48 && layout.trackWidth === 40)
          assert.ok(Math.abs(layout.rightGap) < 1)
          assert.ok(!layout.showsTarget)
        }
      }
      await toggle.press('Space')
      await settingsPage.getByRole('switch', { name: labels.ports, exact: true }).waitFor()
      await settingsPage.close()
    }
    console.log('PASS configuration override layout, 320–1040 px, English and Chinese, text scaling and keyboard focus')
    await checkSetupErrors(browser)
    await checkSignInLayout(browser)
    await require('./sync.cjs')(browser, serveAsset, reportError)
    await checkHostRecovery(browser)
    await require('./profile-copy.cjs')(browser, serveAsset, reportError)
    await checkWindowsHost(browser)
    await checkVersionRows(browser)
  } finally {
    await browser?.close()
    server.close()
  }
}

main().catch(error => { console.error(error); process.exitCode = 1 })
