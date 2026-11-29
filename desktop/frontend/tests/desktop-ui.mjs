import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { createServer } from 'node:http'
import { fileURLToPath } from 'node:url'
import { preview } from 'vite'

const { chromium } = createRequire(import.meta.url)(process.argv[2] || 'playwright-core')
const scenarios = ['ready', 'empty', 'missing', 'recovery', 'replacement']

async function expectProfileLayout(card) {
  const overflow = await card.evaluate(card => {
    const area = card.getBoundingClientRect()
    const style = getComputedStyle(card)
    const right = area.right - parseFloat(style.paddingRight) - parseFloat(style.borderRightWidth)
    return [...card.querySelectorAll('button, [role="combobox"]')].flatMap(control => {
      if (control.closest('[inert]')) return []
      const bounds = control.getBoundingClientRect()
      return bounds.right > right + 1 || bounds.bottom > area.bottom + 1
        ? [{ name: control.getAttribute('aria-label') ?? control.textContent, minWidth: getComputedStyle(control.parentElement).minWidth, excess: bounds.right - right }]
        : []
    })
  })
  assert.deepEqual(overflow, [], 'Profile controls must fit inside the card padding')
  const chooser = card.getByRole('combobox')
  assert(!await chooser.count() || await chooser.evaluate(control => {
    const chevron = control.querySelector('.service-profile-chevron')?.getBoundingClientRect()
    const box = control.getBoundingClientRect()
    return chevron && chevron.width > 0 && chevron.right <= box.right
  }), 'a long profile name must leave room for the dropdown chevron')
}

async function expectSettingsLayout(cards, count) {
  await cards.first().waitFor()
  assert.equal(await cards.count(), count)
  const badCards = await cards.evaluateAll(nodes => nodes.flatMap((card, index) => {
    const { top, bottom } = card.getBoundingClientRect()
    const contentBottom = Math.max(...[...card.children].map(child => child.getBoundingClientRect().bottom))
    const nextTop = nodes[index + 1]?.getBoundingClientRect().top ?? Infinity
    return contentBottom > bottom + 1 || bottom > nextTop + 1 || bottom <= top ? [index] : []
  }))
  assert.deepEqual(badCards, [], 'Settings cards must contain their controls and never overlap')
}

const fixture = (scenario, dashboardUrl, systemLanguage = 'en') => {
  const profiles = scenario === 'empty' ? [] : [{ id: 'home', name: 'Home profile with a long name that must fit a narrow desktop window', url: 'https://example.invalid/home' }]
  if (scenario === 'ready') profiles.push({ id: 'other', name: 'Other profile', url: 'https://example.invalid/other' })
  const state = {
    running: false, coreBusy: false, coreExists: scenario !== 'missing', profileReady: profiles.length > 0 && scenario !== 'missing',
    startupStatus: null, elevated: false, permissionPending: false, proxyError: scenario === 'recovery' ? 'Proxy recovery failed' : null,
    programUpdatesEnabled: true,
    localVersion: '1.14.3', profiles, activeProfile: profiles[0] ?? null, sysProxy: true, tunMode: false,
    autoConnectState: 'off', closeBehavior: 'ask', themeMode: 'light', accentColor: '#89b4fa', logToFile: true,
  }
  let startOnBoot = false
  let failNextAdd = scenario === 'replacement'
  let unrestricted = false
  let maximized = false
  let override = '{"custom":true}'
  const emit = (event, payload) => window.__TAURI_INTERNALS__.invoke('plugin:event|emit', { event, payload })
  const calls = []
  const profileMutations = []
  const version = '3.0.1-test.6'
  window.desktopTest = { calls, emit, profileMutations, state }
  mockWindows('main')
  mockIPC(async (command, args) => {
    calls.push(command)
    switch (command) {
      case 'frontend_ready': case 'minimize': case 'minimize_to_tray': return undefined
      case 'plugin:window|is_maximized': return maximized
      case 'plugin:window|is_focused': return true
      case 'plugin:window|toggle_maximize': maximized = !maximized; return undefined
      case 'get_override': return override
      case 'get_default_override': return '{}'
      case 'reset_override': override = '{}'; return undefined
      case 'set_window_theme':
        if (scenario === 'missing') throw new Error('Mica unavailable')
        return undefined
      case 'get_init_data': return structuredClone(state)
      case 'get_system_ui_language': return systemLanguage
      case 'get_app_log': return '[INFO] Application started\n'
      case 'get_dashboard_panel': return dashboardUrl
      case 'get_unrestricted_ports': return scenario === 'ready' && args.id === 'home' ? unrestricted : null
      case 'set_unrestricted_ports': {
        const running = state.running
        await emit('core-busy', true)
        if (running) {
          await emit('core-restarting')
          await emit('status', false)
        }
        await new Promise(resolve => setTimeout(resolve, 180))
        if (running) await emit('status', true)
        await emit('core-busy', false)
        if (window.desktopTest.failPortSave) throw new Error('Port change failed')
        unrestricted = args.enabled
        return undefined
      }
      case 'restart_core':
        await emit('core-busy', true)
        await emit('core-restarting')
        await emit('status', true)
        await emit('core-busy', false)
        return 'Success'
      case 'get_product_version': return version
      case 'check_program_update': return { version, changelog: '' }
      case 'get_start_on_boot': return startOnBoot
      case 'set_start_on_boot': startOnBoot = args.enabled; return startOnBoot
      case 'set_auto_connect': state.autoConnectState = args.state; return 'Success'
      case 'save_theme': state.themeMode = args.mode; return 'Success'
      case 'add_profile': {
        if (failNextAdd) {
          failNextAdd = false
          throw new Error('Subscription download failed')
        }
        const profile = { id: args.id, name: args.name, url: args.url }
        state.profiles.push(profile)
        return profile
      }
      case 'select_profile':
        profileMutations.push(command)
        state.activeProfile = state.profiles.find(profile => profile.id === args.id)
        return 'Success'
      case 'delete_profile':
        profileMutations.push(command)
        state.profiles = state.profiles.filter(profile => profile.id !== args.id)
        if (state.activeProfile?.id === args.id) state.activeProfile = null
        return undefined
      case 'recover_system_proxy': state.proxyError = null; return undefined
      case 'read_profile_configuration': return { filename: `${args.id}.json`, content: '{"fixture":true}' }
      case 'save_mode':
        await new Promise(resolve => setTimeout(resolve, 180))
        state.tunMode = args.tunMode
        state.sysProxy = args.sysProxy
        return 'Success'
      case 'apply_state':
        if (state.running && args.targetTun && args.targetProxy) {
          await new Promise(resolve => setTimeout(resolve, 150))
          await emit('state-sync', { tunMode: false, sysProxy: true })
          return 'Error: Mode change failed'
        }
        if (args.targetTun && !state.elevated) {
          state.permissionPending = true
          await emit('permission-required', { pending: true, prompt: true })
          throw { code: 'permission_required' }
        }
        state.coreBusy = true
        await emit('core-busy', true)
        await emit(args.targetTun || args.targetProxy ? 'core-starting' : 'core-stopping')
        await new Promise(resolve => setTimeout(resolve, 100))
        state.running = args.targetTun || args.targetProxy
        await emit('status', state.running)
        state.coreBusy = false
        await emit('core-busy', false)
        return state.running ? 'Success' : 'Stopped'
      default: throw new Error(`Unexpected IPC: ${command}`)
    }
  }, { shouldMockEvents: true })
}

const mock = (await readFile(new URL('../node_modules/@tauri-apps/api/mocks.js', import.meta.url), 'utf8')).replace(/export \{[^}]*\};?/, '')
const server = await preview({ root: fileURLToPath(new URL('../', import.meta.url)), preview: { host: '127.0.0.1', port: 0 } })
const url = `http://127.0.0.1:${server.httpServer.address().port}`
const panelServer = createServer((_request, response) => {
  response.setHeader('Content-Type', 'text/html')
  response.end('<!doctype html><h1>Dashboard fixture</h1><button onclick="this.textContent=\'Visited\'">Overview</button>')
})
await new Promise(resolve => panelServer.listen(0, '127.0.0.1', resolve))
const dashboardUrl = `http://127.0.0.1:${panelServer.address().port}/dashboard/`
let browser
let webServer
try {
  browser = await chromium.launch({ channel: process.env.SING_MAN_BROWSER || 'msedge' })
  for (const scenario of scenarios) {
    const page = await browser.newPage({ viewport: { width: 1040, height: 720 }, reducedMotion: 'reduce' })
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.addInitScript(`${mock}\n(${fixture.toString()})(${JSON.stringify(scenario)}, ${JSON.stringify(dashboardUrl)})`)
    await page.goto(url)
    const button = name => page.getByRole('button', { name, exact: true })
    const tab = name => page.getByRole('tab', { name, exact: true })
    const sheet = page.getByRole('dialog', { name: 'Service controls' })
    const profileCard = sheet.getByRole('region', { name: 'Profile', exact: true })
    const toggle = page.getByRole('switch', { name: 'sing-box service' })
    const cards = page.locator('.settings-content > .settings-card')
    await page.waitForFunction(() => window.desktopTest.calls.includes('frontend_ready'))
    assert.equal(await page.title(), 'Sing Man')
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 1040)

    if (scenario === 'empty') {
      await button('Manage profiles').click()
      await page.getByRole('region', { name: 'Manage profiles' }).getByRole('textbox', { name: 'Name' }).waitFor()
      assert.equal(await page.getByRole('dialog').count(), 0)
    } else if (scenario === 'missing') {
      await page.waitForFunction(() => window.desktopTest.calls.includes('set_window_theme'))
      assert.equal(await page.locator('[data-native-mica]').count(), 0)
      await button('Set up sing-box').click()
      await button('Download').waitFor()
      await expectSettingsLayout(cards, 3)
    } else if (scenario === 'recovery') {
      await button('Recover system proxy').click()
      await page.getByRole('heading', { name: 'Start sing-box to open the dashboard' }).waitFor()
      await button('Service controls').click()
      await button('Edit profiles').click()
      const profiles = page.getByRole('region', { name: 'Manage profiles' })
      await profiles.getByRole('button', { name: 'Add profile' }).click()
      await profiles.getByRole('textbox', { name: 'Name', exact: true }).last().fill('Second profile')
      await profiles.getByRole('textbox', { name: 'Subscription URL' }).last().fill('https://example.invalid/second')
      await profiles.getByRole('button', { name: 'Save', exact: true }).click()
      await profiles.waitFor({ state: 'hidden' })
      assert.equal(await page.evaluate(() => window.desktopTest.state.profiles.at(-1).name), 'Second profile')
      assert.equal(await page.evaluate(() => window.desktopTest.state.running), false)
    } else if (scenario === 'replacement') {
      await button('Service controls').click()
      await button('Edit profiles').click()
      const profiles = page.getByRole('region', { name: 'Manage profiles' })
      await profiles.getByRole('button', { name: /^Delete Home profile/ }).click()
      await profiles.getByRole('button', { name: 'Add profile' }).click()
      await profiles.getByRole('textbox', { name: 'Name', exact: true }).fill('Replacement')
      await profiles.getByRole('textbox', { name: 'Subscription URL' }).fill('https://example.invalid/replacement')
      await profiles.getByRole('button', { name: 'Save', exact: true }).click()
      await profiles.getByText('Subscription download failed', { exact: true }).waitFor()
      assert.deepEqual(await page.evaluate(() => window.desktopTest.profileMutations), [])
      assert.equal(await page.evaluate(() => window.desktopTest.state.activeProfile.id), 'home')
      await profiles.getByRole('button', { name: 'Save', exact: true }).click()
      await profiles.waitFor({ state: 'hidden' })
      assert.deepEqual(await page.evaluate(() => window.desktopTest.profileMutations), ['select_profile', 'delete_profile'])
      assert.equal(await page.evaluate(() => window.desktopTest.state.activeProfile.name), 'Replacement')
    } else {
      await page.locator('[data-native-mica="windows"]').waitFor()
      await button('Maximize').click()
      await button('Restore window').click()
      await button('Maximize').waitFor()
      await button('Service controls').press('Enter')
      await sheet.waitFor()
      await page.waitForFunction(() => {
        const dialog = document.querySelector('.service-sheet')
        return dialog && dialog.getAnimations().every(animation => animation.playState !== 'running')
      })
      await expectProfileLayout(profileCard)
      const gear = await button('Service controls').boundingBox()
      const flyout = await sheet.boundingBox()
      assert(Math.abs(flyout.x + flyout.width - (gear.x + gear.width)) < 2, 'wide flyout must align with the gear')
      assert.equal(await sheet.getAttribute('aria-modal'), null)
      assert.equal(await sheet.getByRole('button', { name: 'Close service controls' }).count(), 0)
      assert(await profileCard.getByRole('combobox').evaluate(node => node === document.activeElement))
      const quickPorts = sheet.getByRole('switch', { name: 'Proxy all ports' })
      await quickPorts.waitFor()
      assert(await quickPorts.evaluate(node => {
        const row = node.closest('.service-port-row')
        return row?.nextElementSibling?.matches('.service-mode-row')
      }), 'port scope goes above the mode selector')
      const chooser = profileCard.getByRole('combobox')
      await chooser.click()
      await page.getByRole('option', { name: 'Other profile', exact: true }).click()
      await chooser.getByText('Other profile').waitFor()
      await quickPorts.waitFor({ state: 'hidden' })
      await chooser.click()
      await page.getByRole('option', { name: /^Home profile/ }).click()
      await quickPorts.click()
      await quickPorts.and(page.locator(':checked')).waitFor()
      await page.keyboard.press('Escape')
      await sheet.waitFor({ state: 'hidden' })
      await button('Service controls').and(page.locator(':focus')).waitFor()
      await button('Service controls').click()
      await page.getByRole('heading', { name: 'Start sing-box to open the dashboard' }).click()
      await sheet.waitFor({ state: 'hidden' })
      await button('Service controls').click()
      await page.evaluate(() => window.desktopTest.emit('core-busy', true))
      for (const control of [button('Update profile'), button('Edit profiles'), profileCard.getByRole('combobox')]) {
        await control.and(page.locator(':disabled, [aria-disabled="true"]')).waitFor()
      }
      await page.evaluate(() => window.desktopTest.emit('core-busy', false))
      await button('Update profile').and(page.locator(':enabled:not([aria-disabled="true"])')).waitFor()
      for (const viewport of [{ width: 400, height: 480 }, { width: 320, height: 350 }]) {
        await page.setViewportSize(viewport)
        await page.waitForFunction(() => {
          const sheet = document.querySelector('.service-sheet-bottom')
          return sheet && Math.abs(sheet.getBoundingClientRect().bottom - innerHeight) < 2
        })
        assert.equal(await sheet.getAttribute('aria-modal'), 'true')
        await expectProfileLayout(profileCard)
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), viewport.width)
      }
      await page.emulateMedia({ forcedColors: 'active' })
      await expectProfileLayout(profileCard)
      await page.keyboard.press('Escape')
      await sheet.waitFor({ state: 'hidden' })
      await button('Service controls').and(page.locator(':focus')).waitFor()
      await page.emulateMedia({ forcedColors: 'none' })
      await button('Service controls').click()
      await button('Preview profile').press('Enter')
      await page.getByText('{"fixture":true}').waitFor()
      await sheet.waitFor({ state: 'hidden' })
      assert(await page.getByRole('tabpanel', { name: 'Profile preview' }).evaluate(node => node === document.activeElement))
      await button('Back to configuration').click()
      const profileActions = page.getByRole('heading', { name: 'Current profile' }).locator('xpath=ancestor::section[1]').locator('.service-settings-actions button')
      assert.equal(await profileActions.count(), 2)
      assert.deepEqual(await profileActions.evaluateAll(nodes => [...new Set(nodes.map(node => node.offsetHeight))]), [32])
      const ports = page.getByRole('switch', { name: 'Proxy all ports' })
      assert(await ports.isChecked(), 'the settings page uses the same port scope as the quick controls')
      await ports.click()
      await ports.and(page.locator(':not(:checked)')).waitFor()
      await button('Edit').click()
      const editor = page.getByRole('dialog', { name: 'Edit inbound' })
      const inbound = editor.getByRole('textbox', { name: 'Configuration JSON' })
      await inbound.and(page.locator(':enabled')).waitFor()
      await editor.getByRole('button', { name: 'Reset', exact: true }).click()
      const reset = editor.locator('.editor-reset-actions')
      assert(await reset.getByRole('button', { name: 'Cancel' }).evaluate(node => node === document.activeElement))
      assert.equal(await page.getByRole('dialog').count(), 1)
      await page.keyboard.press('Escape')
      await reset.waitFor({ state: 'hidden' })
      assert.match(await inbound.inputValue(), /custom/)
      await editor.getByRole('button', { name: 'Reset', exact: true }).click()
      await reset.getByRole('button', { name: 'Reset' }).click()
      await page.waitForFunction(() => document.querySelector('.editor-input')?.value === '{}')
      await editor.getByRole('button', { name: 'Cancel', exact: true }).click()
      await tab('Logs').click()
      await page.getByText('[INFO] Application started').waitFor()
      await tab('Application').click()
      await expectSettingsLayout(cards, 3)
      const about = page.getByRole('heading', { name: 'About' }).locator('xpath=ancestor::section[1]')
      await about.getByText('Windows', { exact: true }).waitFor()
      await page.getByRole('switch', { name: 'Run at startup' }).check()
      await button('Back to dashboard').click()
      await page.setViewportSize({ width: 1040, height: 720 })
      await toggle.click()
      const panel = page.frameLocator('iframe[title="sing-box Dashboard"]')
      await panel.getByRole('button', { name: 'Overview' }).waitFor()
      const dashboardFrame = await page.locator('iframe').elementHandle()
      await button('Service controls').click()
      await sheet.getByText('Mixed', { exact: true }).click()
      await sheet.getByText('Error: Mode change failed', { exact: true }).waitFor()
      assert(await sheet.getByRole('radio', { name: 'Proxy', exact: true }).isChecked())
      assert(await dashboardFrame.evaluate(frame => frame.isConnected), 'a mode change keeps the dashboard iframe mounted')
      assert(!(await quickPorts.isChecked()), 'the quick controls receive changes made in settings')
      await profileCard.evaluate(node => {
        window.quickProfileChanges = 0
        const observer = new MutationObserver(records => { window.quickProfileChanges += records.length })
        observer.observe(node, { attributes: true, childList: true, subtree: true })
      })
      const currentMode = sheet.getByRole('radiogroup', { name: 'Mode' })
      const surfaceBeforePortChange = await sheet.elementHandle()
      const beforePortWrites = await page.evaluate(() => window.desktopTest.calls.filter(call => call === 'set_unrestricted_ports').length)
      await quickPorts.press('Space')
      await quickPorts.and(page.locator('[aria-busy="true"]')).waitFor()
      assert(!(await quickPorts.isChecked()), 'port change waits for the host before updating the switch')
      assert.equal(await currentMode.getAttribute('data-selected'), '0')
      assert(await dashboardFrame.evaluate(frame => frame.isConnected), 'the runtime restart keeps the dashboard iframe mounted')
      assert(await quickPorts.evaluate(node => node === document.activeElement))
      await page.keyboard.press('Space')
      await quickPorts.and(page.locator(':checked[aria-busy="false"]')).waitFor()
      assert.equal(await page.evaluate(() => window.desktopTest.calls.filter(call => call === 'set_unrestricted_ports').length), beforePortWrites + 1)
      assert.equal(await page.evaluate(() => window.quickProfileChanges), 0)
      assert(await surfaceBeforePortChange.evaluate(node => node.isConnected))
      assert(await dashboardFrame.evaluate(frame => frame.isConnected))
      await page.evaluate(() => { window.desktopTest.failPortSave = true })
      await quickPorts.click()
      await sheet.getByText('Port change failed').waitFor()
      assert(await quickPorts.isChecked(), 'a failed port change leaves the confirmed value selected')
      assert(await dashboardFrame.evaluate(frame => frame.isConnected))
      await page.keyboard.press('Escape')
      await sheet.waitFor({ state: 'hidden' })
      await button('Service controls').click()
      await panel.getByRole('button', { name: 'Overview' }).click()
      await sheet.waitFor({ state: 'hidden' })
      await button('Service controls').click()
      await button('Settings').click()
      await button('Back to dashboard').click()
      await panel.getByRole('button', { name: 'Visited' }).waitFor()
      await toggle.click()
      await page.getByRole('heading', { name: 'Start sing-box to open the dashboard' }).waitFor()
      await button('Service controls').click()
      const modeGroup = sheet.getByRole('radiogroup', { name: 'Mode' })
      await profileCard.evaluate(node => {
        window.quickProfileChanges = 0
        const observer = new MutationObserver(records => { window.quickProfileChanges += records.length })
        observer.observe(node, { attributes: true, childList: true, subtree: true })
      })
      const surface = await sheet.elementHandle()
      await modeGroup.getByRole('radio', { name: 'Proxy' }).press('ArrowRight')
      await modeGroup.and(page.locator('[aria-busy="true"][data-selected="0"]')).waitFor()
      await page.keyboard.press('ArrowRight')
      await page.waitForFunction(() => window.desktopTest.state.tunMode)
      await modeGroup.and(page.locator('[data-selected="1"]')).waitFor()
      assert(await modeGroup.getByRole('radio', { name: 'TUN' }).isChecked())
      assert(await surface.evaluate(node => node.isConnected))
      assert.equal(await page.evaluate(() => window.quickProfileChanges), 0, 'mode switches leave profile controls untouched')
      assert.equal(await page.evaluate(() => window.desktopTest.calls.filter(call => call === 'save_mode').length), 1)
      const slider = await modeGroup.evaluate(node => {
        const style = getComputedStyle(node, '::before')
        return { duration: parseFloat(style.transitionDuration), x: new DOMMatrix(style.transform).m41, width: parseFloat(style.width) }
      })
      assert(slider.duration < 0.001)
      assert(slider.width > 0 && Math.abs(slider.x - slider.width - 2) < 1)
      await page.emulateMedia({ reducedMotion: 'no-preference' })
      assert.equal(await modeGroup.evaluate(node => getComputedStyle(node, '::before').transitionDuration), '0.25s')
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.keyboard.press('Escape')
      await toggle.click()
      const permission = page.getByRole('dialog', { name: 'Administrator permission' })
      await permission.getByRole('button', { name: 'Cancel' }).click()
      await permission.waitFor({ state: 'hidden' })
      await button('Close').click()
      await page.getByRole('dialog', { name: 'Exit options' }).getByRole('button', { name: 'Minimize' }).click()
      await page.waitForFunction(() => window.desktopTest.calls.includes('minimize_to_tray'))
    }
    assert.deepEqual(errors, [])
    console.log(`PASS ${scenario}`)
    await page.close()
  }
  const animated = await browser.newPage({ viewport: { width: 400, height: 480 }, reducedMotion: 'no-preference' })
  await animated.addInitScript(`${mock}\n(${fixture.toString()})('ready', ${JSON.stringify(dashboardUrl)})`)
  await animated.addInitScript(() => {
    window.sheetFrames = []
    const animate = Element.prototype.animate
    Element.prototype.animate = function (frames, options) {
      if (this.matches('.service-sheet-bottom')) window.sheetFrames.push(frames)
      return animate.call(this, frames, options)
    }
  })
  await animated.goto(url)
  const gear = animated.getByRole('button', { name: 'Service controls' })
  await gear.press('Enter')
  await animated.locator('.service-sheet-bottom').waitFor()
  await animated.waitForFunction(() => document.querySelector('.service-sheet-bottom').getAnimations()
    .every(animation => !animation.pending && animation.playState !== 'running'))
  await animated.keyboard.press('Escape')
  await animated.getByRole('dialog', { name: 'Service controls' }).waitFor({ state: 'hidden' })
  await gear.and(animated.locator(':focus')).waitFor()
  const motion = await animated.evaluate(() => window.sheetFrames.map(frames => frames.filter(frame => frame.transform).map(frame => frame.transform)))
  assert.deepEqual(motion, [['translateY(100%)', 'translateY(0)'], ['translateY(0)', 'translateY(100%)']])
  await animated.close()
  console.log('PASS bottom sheet directional motion and exit focus')
  const chinese = await browser.newPage({ viewport: { width: 320, height: 420 }, locale: 'en-US', reducedMotion: 'reduce', hasTouch: true })
  await chinese.addInitScript(`${mock}\n(${fixture.toString()})('ready', ${JSON.stringify(dashboardUrl)}, 'zh-Hans')`)
  await chinese.goto(url)
  await chinese.locator('html[lang="zh-Hans"]').waitFor()
  const chineseGear = chinese.getByRole('button', { name: '服务控制' })
  await chineseGear.click()
  const chineseSheet = chinese.getByRole('dialog', { name: '服务控制' })
  const open = chineseSheet.getByRole('button', { name: '设置', exact: true })
  const close = chineseSheet.getByRole('button', { name: '关闭服务控制' })
  const [openBox, closeBox] = await Promise.all([open.boundingBox(), close.boundingBox()])
  assert(openBox.x < closeBox.x && closeBox.x + closeBox.width <= 320, 'sheet header actions must fit side by side')
  assert(openBox.height >= 44 && closeBox.height >= 44 && closeBox.width >= 44, 'touch controls need 44px targets')
  const [headingBox, titleRow] = await Promise.all([
    chineseSheet.getByRole('heading', { name: '服务控制' }).boundingBox(),
    chineseSheet.locator('.service-sheet-heading').boundingBox(),
  ])
  assert(Math.abs(headingBox.y + headingBox.height / 2 - (openBox.y + openBox.height / 2)) < 2)
  assert.equal(titleRow.width, await chineseSheet.evaluate(node => node.clientWidth), 'the title and actions share the full-width header')
  assert((await chineseSheet.getByRole('switch', { name: '代理所有端口' }).boundingBox()).height >= 44)
  await close.click()
  await chineseSheet.waitFor({ state: 'hidden' })
  await chineseGear.and(chinese.locator(':focus')).waitFor()
  await chineseGear.click()
  await open.click()
  await chinese.getByRole('tabpanel', { name: '配置', exact: true }).getByRole('switch', { name: '代理所有端口' }).waitFor()
  await chinese.getByRole('tab', { name: '应用设置' }).click()
  await chinese.getByRole('combobox', { name: '界面语言' }).click()
  await chinese.getByRole('option', { name: 'English' }).click()
  await chinese.getByRole('tab', { name: 'Application' }).waitFor()
  assert.equal(await chinese.locator('html').getAttribute('lang'), 'en')
  await chinese.reload()
  await chinese.getByRole('button', { name: 'Service controls' }).click()
  await chinese.getByRole('button', { name: 'Settings', exact: true }).click()
  await chinese.getByRole('tab', { name: 'Application' }).click()
  await chinese.getByRole('combobox', { name: 'Language' }).click()
  await chinese.getByRole('option', { name: 'System' }).click()
  await chinese.getByRole('tab', { name: '应用设置' }).waitFor()
  await chinese.close()
  console.log('PASS Windows display language, header actions, immediate language changes and persistence')
  webServer = await preview({ root: fileURLToPath(new URL('../../../ui/', import.meta.url)), preview: { host: '127.0.0.1', port: 0 } })
  const webPage = await browser.newPage({ viewport: { width: 360, height: 540 }, locale: 'de-DE', reducedMotion: 'reduce' })
  await webPage.goto(`http://127.0.0.1:${webServer.httpServer.address().port}/?product=web`)
  await webPage.getByRole('button', { name: 'Service controls', exact: true }).click()
  const webSheet = webPage.getByRole('dialog', { name: 'Service controls' })
  await expectProfileLayout(webSheet.getByRole('region', { name: 'Remote configuration' }))
  assert.equal(await webPage.title(), 'Sing Man')
  await webSheet.getByRole('button', { name: 'Settings', exact: true }).click()
  await webPage.getByRole('tab', { name: 'Application' }).click()
  await webPage.getByText('OpenWrt', { exact: true }).waitFor()
  await expectSettingsLayout(webPage.locator('.settings-page > .settings-card'), 3)
  assert.equal(await webPage.evaluate(() => document.documentElement.scrollWidth), 360)
  await webPage.evaluate(() => {
    Object.defineProperty(navigator, 'languages', { configurable: true, value: ['de-DE', 'zh-Hans'] })
    window.dispatchEvent(new Event('languagechange'))
  })
  await webPage.getByRole('tab', { name: '应用设置' }).waitFor()
  console.log('PASS webui layout, language fallback and languagechange')
  const chineseWeb = await browser.newPage({ viewport: { width: 360, height: 540 }, locale: 'zh-TW', reducedMotion: 'reduce' })
  await chineseWeb.goto(`http://127.0.0.1:${webServer.httpServer.address().port}/?product=web`)
  await chineseWeb.locator('html[lang="zh-Hans"]').waitFor()
  await chineseWeb.getByRole('button', { name: '服务控制' }).click()
  await chineseWeb.getByRole('button', { name: '设置', exact: true }).click()
  await chineseWeb.getByRole('tab', { name: '应用设置' }).click()
  await chineseWeb.getByRole('combobox', { name: '界面语言' }).click()
  await chineseWeb.getByRole('option', { name: 'English' }).click()
  await chineseWeb.getByRole('tab', { name: 'Application' }).waitFor()
  await chineseWeb.reload()
  await chineseWeb.getByRole('button', { name: 'Service controls' }).waitFor()
  assert.equal(await chineseWeb.locator('html').getAttribute('lang'), 'en')
  console.log('PASS browser locale and manual language persistence')
  const compare = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: 'en-US', reducedMotion: 'reduce' })
  await compare.goto(`http://127.0.0.1:${webServer.httpServer.address().port}/?view=compare`)
  const desktopPreview = compare.getByRole('region', { name: 'Desktop', exact: true })
  const webPreview = compare.getByRole('region', { name: 'WebUI', exact: true })
  await desktopPreview.getByRole('button', { name: 'Service controls', exact: true }).click()
  const desktopModes = compare.getByRole('dialog', { name: 'Service controls' }).getByRole('radiogroup', { name: 'Mode' })
  await desktopModes.getByRole('radio', { name: 'TUN', exact: true }).waitFor()
  await webPreview.getByRole('button', { name: 'Service controls', exact: true }).click()
  const webControls = compare.getByRole('dialog', { name: 'Service controls' })
  const webModes = webControls.getByRole('radiogroup', { name: 'Ports' })
  await webModes.getByText('Common ports').click()
  await webModes.getByRole('radio', { name: 'Common ports' }).and(compare.locator(':checked')).waitFor()
  await webControls.getByRole('button', { name: 'Update profile' }).click()
  await webControls.getByRole('button', { name: 'Update profile' }).and(compare.locator(':enabled')).waitFor()
  await webControls.getByRole('button', { name: 'Settings', exact: true }).click()
  await webPreview.getByRole('button', { name: 'Restore previous' }).waitFor()
  assert.equal(await compare.locator('.speed-chart, .dashboard-card').count(), 0)
  await compare.close()
  console.log('PASS comparison preview uses the shared shell and preserves WebUI operations')
} finally {
  await browser?.close()
  await webServer?.close()
  await server.close()
  await new Promise(resolve => panelServer.close(resolve))
}
