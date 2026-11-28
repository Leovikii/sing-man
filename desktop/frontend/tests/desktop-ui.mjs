import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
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
  const centerOffset = await card.evaluate(card => {
    if (!card.classList.contains('profile-card-collapsed')) return 0
    const bounds = card.getBoundingClientRect()
    const heading = card.querySelector('.card-heading').getBoundingClientRect()
    return Math.abs((heading.top + heading.bottom - bounds.top - bounds.bottom) / 2)
  })
  assert(centerOffset <= 1, 'The collapsed Profile heading must be vertically centered')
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

const fixture = (scenario) => {
  const profiles = scenario === 'empty' ? [] : [{ id: 'home', name: 'Home profile with a long name that must fit a narrow desktop window', url: 'https://example.invalid/home' }]
  const state = {
    running: false, coreBusy: false, coreExists: scenario !== 'missing', profileReady: profiles.length > 0 && scenario !== 'missing',
    startupStatus: null, elevated: false, permissionPending: false, proxyError: scenario === 'recovery' ? 'Proxy recovery failed' : null,
    programUpdatesEnabled: true,
    localVersion: '1.14.3', profiles, activeProfile: profiles[0] ?? null, sysProxy: true, tunMode: false,
    autoConnectState: 'off', closeBehavior: 'ask', themeMode: 'light', accentColor: '#89b4fa', logToFile: true,
  }
  let startOnBoot = false
  let failNextAdd = scenario === 'replacement'
  const emit = (event, payload) => window.__TAURI_INTERNALS__.invoke('plugin:event|emit', { event, payload })
  const calls = []
  const profileMutations = []
  const version = '3.0.1-test.1'
  window.desktopTest = { calls, emit, profileMutations, state }
  mockIPC(async (command, args) => {
    calls.push(command)
    switch (command) {
      case 'frontend_ready': case 'minimize': case 'minimize_to_tray': return undefined
      case 'set_window_theme':
        if (scenario === 'missing') throw new Error('Mica unavailable')
        return undefined
      case 'get_init_data': return structuredClone(state)
      case 'get_app_log': return '[INFO] Application started\n'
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
        state.tunMode = args.tunMode
        state.sysProxy = args.sysProxy
        return 'Success'
      case 'apply_state':
        if (state.running && args.targetTun && args.targetProxy) {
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
let browser
let webServer
try {
  browser = await chromium.launch({ channel: process.env.SING_MAN_BROWSER || 'msedge' })
  for (const scenario of scenarios) {
    const page = await browser.newPage({ viewport: { width: 400, height: 720 }, reducedMotion: 'reduce' })
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.addInitScript(`${mock}\n(${fixture.toString()})(${JSON.stringify(scenario)})`)
    await page.goto(url)
    const button = name => page.getByRole('button', { name, exact: true })
    const status = page.getByRole('region', { name: 'Service status' })
    const profileCard = page.getByRole('region', { name: 'Profile', exact: true })
    const cards = page.locator('.settings-content > .settings-card')
    await page.waitForFunction(() => window.desktopTest.calls.includes('frontend_ready'))
    assert.equal(await page.title(), 'Sing Man')
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 400)
    if (scenario === 'empty') {
      await status.getByText('Configuration missing', { exact: true }).waitFor()
      await profileCard.getByText('No profile found', { exact: true }).waitFor()
      assert.equal(await profileCard.getByRole('combobox').count(), 0)
      await profileCard.getByRole('button', { name: 'Add profile' }).click()
      await page.getByRole('dialog', { name: 'Manage profiles' }).waitFor()
    } else if (scenario === 'missing') {
      await status.getByText('Core missing', { exact: true }).waitFor()
      await page.waitForFunction(() => window.desktopTest.calls.includes('set_window_theme'))
      assert.equal(await page.locator('[data-native-mica]').count(), 0)
      await button('Install kernel').click()
      await button('Download').waitFor()
      await expectSettingsLayout(cards, 4)
    } else if (scenario === 'recovery') {
      await status.getByText('Recovery failed', { exact: true }).waitFor()
      await button('Retry').click()
      await status.getByText('Offline', { exact: true }).waitFor()
      await button('Manage profiles').click()
      const profiles = page.getByRole('dialog', { name: 'Manage profiles' })
      await profiles.getByRole('button', { name: 'Add profile' }).click()
      await profiles.getByRole('textbox', { name: 'Name', exact: true }).last().fill('Second profile')
      await profiles.getByRole('textbox', { name: 'Subscription URL' }).last().fill('https://example.invalid/second')
      await profiles.getByRole('button', { name: 'Save', exact: true }).click()
      await profiles.waitFor({ state: 'hidden' })
      assert.equal(await page.evaluate(() => window.desktopTest.state.profiles.at(-1).name), 'Second profile')
      assert.equal(await page.evaluate(() => window.desktopTest.state.running), false)
    } else if (scenario === 'replacement') {
      await button('Manage profiles').click()
      const profiles = page.getByRole('dialog', { name: 'Manage profiles' })
      await profiles.getByRole('button', { name: /^Delete Home profile/ }).click()
      await profiles.getByRole('button', { name: 'Add profile' }).click()
      await profiles.getByRole('textbox', { name: 'Name', exact: true }).fill('Replacement')
      await profiles.getByRole('textbox', { name: 'Subscription URL' }).fill('https://example.invalid/replacement')
      const save = profiles.getByRole('button', { name: 'Save', exact: true })
      await save.click()
      await profiles.getByText('Subscription download failed', { exact: true }).waitFor()
      assert.deepEqual(await page.evaluate(() => window.desktopTest.profileMutations), [])
      assert.equal(await page.evaluate(() => window.desktopTest.state.activeProfile.id), 'home')
      await save.click()
      await profiles.waitFor({ state: 'hidden' })
      assert.deepEqual(await page.evaluate(() => window.desktopTest.profileMutations), ['select_profile', 'delete_profile'])
      assert.deepEqual(await page.evaluate(() => window.desktopTest.state.profiles.map(profile => profile.name)), ['Replacement'])
      assert.equal(await page.evaluate(() => window.desktopTest.state.activeProfile.name), 'Replacement')
    } else {
      await page.locator('[data-native-mica="windows"]').waitFor()
      await status.getByText('Offline', { exact: true }).waitFor()
      const profileUpdate = button('Update profile')
      const tunMode = page.getByRole('radio', { name: 'TUN', exact: true })
      await page.evaluate(async () => {
        await window.desktopTest.emit('core-busy', true)
        await window.desktopTest.emit('log', 'Working on a native operation')
      })
      for (const control of [profileUpdate, button('Manage profiles'), profileCard.getByRole('combobox'), tunMode]) {
        await control.and(page.locator(':disabled, [aria-disabled="true"]')).waitFor()
      }
      await page.evaluate(() => window.desktopTest.emit('core-busy', false))
      await profileUpdate.and(page.locator(':enabled:not([aria-disabled="true"])')).waitFor()
      await expectProfileLayout(profileCard)
      await page.setViewportSize({ width: 400, height: 480 })
      await expectProfileLayout(profileCard)
      await page.setViewportSize({ width: 320, height: 540 })
      await expectProfileLayout(profileCard)
      await page.emulateMedia({ forcedColors: 'active' })
      await expectProfileLayout(profileCard)
      const preview = button('Preview configuration')
      await preview.press('Enter')
      const config = page.getByRole('dialog', { name: 'Preview configuration' })
      await config.getByText('{"fixture":true}').waitFor()
      await page.keyboard.press('Escape')
      await config.waitFor({ state: 'hidden' })
      assert(await preview.evaluate(element => element === document.activeElement))
      await page.emulateMedia({ forcedColors: 'none' })
      await button('Start').click()
      await status.getByText('System Proxy', { exact: true }).waitFor()
      await expectProfileLayout(profileCard)
      await page.setViewportSize({ width: 400, height: 720 })
      await page.evaluate(() => window.desktopTest.emit('traffic-update', { upload: 4096, download: 8192 }))
      await status.getByText('4.0 KB/s').waitFor()
      await page.getByRole('radio', { name: 'Mixed', exact: true }).press('Space')
      const error = page.getByLabel('Error details', { exact: true })
      await error.waitFor()
      assert.equal(await error.textContent(), 'Error: Mode change failed')
      assert(await page.getByRole('radio', { name: 'Proxy', exact: true }).isChecked())
      await button('Dismiss error').click()
      await button('Stop').click()
      await status.getByText('Offline', { exact: true }).waitFor()
      await page.getByRole('radio', { name: 'TUN', exact: true }).check()
      await page.waitForFunction(() => window.desktopTest.state.tunMode)
      await button('Start').click()
      const permission = page.getByRole('dialog', { name: 'Administrator permission' })
      await permission.waitFor()
      await permission.getByRole('button', { name: 'Cancel' }).click()
      await status.getByText('Authorization required').waitFor()
      await button('Settings').click()
      await page.getByRole('heading', { name: 'About' }).waitFor()
      const about = page.getByRole('heading', { name: 'About' }).locator('xpath=ancestor::section[1]')
      await about.getByText('Windows', { exact: true }).waitFor()
      assert.equal(await about.getByText(/Desktop|WebUI/).count(), 0)
      const autostart = page.getByRole('switch', { name: 'Run at startup' })
      await autostart.check()
      await page.waitForFunction(() => window.desktopTest.state.autoConnectState === 'smart')
      await expectSettingsLayout(cards, 4)
      await page.setViewportSize({ width: 360, height: 540 })
      await expectSettingsLayout(cards, 4)
      await button('Close').click()
      await page.getByRole('dialog', { name: 'Exit options' }).getByRole('button', { name: 'Minimize' }).click()
      await page.waitForFunction(() => window.desktopTest.calls.includes('minimize_to_tray'))
    }
    assert.deepEqual(errors, [])
    console.log(`PASS ${scenario}`)
    await page.close()
  }
  webServer = await preview({ root: fileURLToPath(new URL('../../../ui/', import.meta.url)), preview: { host: '127.0.0.1', port: 0 } })
  const webPage = await browser.newPage({ viewport: { width: 360, height: 540 }, reducedMotion: 'reduce' })
  await webPage.goto(`http://127.0.0.1:${webServer.httpServer.address().port}/?product=web`)
  await webPage.locator('.dashboard-page[data-appearance="webui"]').waitFor()
  await expectProfileLayout(webPage.locator('.profile-card'))
  assert.equal(await webPage.title(), 'Sing Man')
  await webPage.getByRole('button', { name: '设置', exact: true }).click()
  const about = webPage.getByRole('heading', { name: '关于' }).locator('xpath=ancestor::section[1]')
  await about.getByText('OpenWrt', { exact: true }).waitFor()
  await expectSettingsLayout(webPage.locator('.settings-page > .settings-card'), 3)
  assert.equal(await webPage.evaluate(() => document.documentElement.scrollWidth), 360)
  console.log('PASS webui shared layout and platform label')
} finally {
  await browser?.close()
  await webServer?.close()
  await server.close()
}
