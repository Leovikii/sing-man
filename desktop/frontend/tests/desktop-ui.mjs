import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { createServer } from 'node:http'
import { fileURLToPath } from 'node:url'
import { preview } from 'vite'

const { chromium } = createRequire(import.meta.url)(process.argv[2] || 'playwright-core')
const scenarios = ['ready', 'empty', 'missing', 'recovery', 'replacement']
const { version: appVersion } = JSON.parse(await readFile(new URL('../package.json', import.meta.url), 'utf8'))
const [major, minor, patch] = appVersion.split('-')[0].split('.').map(Number)
const updateVersion = `${major}.${minor}.${patch + 1}`

async function expectServiceDimensions(sheet, controlHeight, width) {
  const sizes = await sheet.evaluate(element => {
    const measure = selector => [...element.querySelectorAll(selector)]
      .filter(control => !control.closest('[data-overflowing]'))
      .map(control => {
        const { width, height } = control.getBoundingClientRect()
        return [Math.round(width), Math.round(height)]
      })
    return {
      width: Math.round(element.getBoundingClientRect().width),
      heading: measure('.service-sheet-heading')[0][1],
      icons: measure('.ui-icon-button'),
      profileActions: measure('.profile-action-button'),
      selector: measure('.fui-Dropdown'),
      dropdownHitArea: measure('[role="combobox"]'),
      segments: measure('.service-mode-label'),
      track: measure('.fui-Switch__indicator'),
      switchHitArea: measure('input[role="switch"]'),
    }
  })
  assert.equal(sizes.width, width)
  assert.equal(sizes.heading, controlHeight + 16)
  for (const size of sizes.icons) assert.deepEqual(size, [controlHeight, controlHeight])
  for (const size of sizes.profileActions) assert.deepEqual(size, [120, controlHeight])
  for (const [w, h] of sizes.selector) assert(w === 160 && h === controlHeight, `configuration selector measures ${w} × ${h}`)
  for (const [, h] of sizes.dropdownHitArea) assert.equal(h, controlHeight)
  for (const [w, h] of sizes.segments) assert(w >= 44 && h >= controlHeight, `mode segment measures ${w} × ${h}`)
  for (const size of sizes.track) assert.deepEqual(size, [40, 20])
  for (const [w, h] of sizes.switchHitArea) assert(w >= 44 && h === controlHeight, `switch hit area measures ${w} × ${h}`)
}

async function expectProfileLayout(card) {
  const overflow = await card.evaluate(card => {
    const area = card.getBoundingClientRect()
    const style = getComputedStyle(card)
    const right = area.right - parseFloat(style.paddingRight) - parseFloat(style.borderRightWidth)
    return [...card.querySelectorAll('button, [role="combobox"], input')].flatMap(control => {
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
    const chevron = control.querySelector('.ui-select-chevron')?.getBoundingClientRect()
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

async function expectDropdownSelection(listbox, name) {
  const option = listbox.getByRole('option', { name, selected: true })
  const marker = option.locator('.dropdown-selection-bar')
  await marker.waitFor()
  const { width, height } = await marker.boundingBox()
  assert(Math.abs(width - 3) < 1 && Math.abs(height - 16) < 1)
  assert.equal(await option.locator('.fui-Option__checkIcon svg').count(), 0)
  assert.equal(await listbox.getByRole('option', { selected: false }).first().locator('.dropdown-selection-bar').isVisible(), false)
}

async function selectAppearance(page, provider) {
  const colorPicker = page.getByRole('combobox', { name: 'Color scheme', exact: true })
  const picker = await colorPicker.evaluate(element => {
    const dropdown = element.closest('.fui-Dropdown')
    const row = element.closest('.setting-row')
    return { width: dropdown.offsetWidth, rowWidth: row.clientWidth, height: dropdown.offsetHeight, hitHeight: element.offsetHeight }
  })
  assert.equal(picker.width, Math.min(160, picker.rowWidth))
  assert.equal(picker.height, 32)
  assert.equal(picker.hitHeight, 32)
  const choose = async (label, name) => {
    await page.getByRole('combobox', { name: label, exact: true }).click()
    await page.getByRole('option', { name, exact: true }).click()
  }
  const palettes = new Set()
  for (const mode of ['Light', 'Dark']) {
    await choose('Theme', mode)
    const surfaces = new Set()
    const accents = new Set()
    for (const [name, value] of [['Pink', 'pink'], ['Purple', 'mauve'], ['Blue', 'blue']]) {
      await choose('Color scheme', name)
      const selected = provider.and(page.locator(`[data-theme="${mode.toLowerCase()}"][data-color-scheme="${value}"]`))
      await selected.waitFor()
      const [windowColor, accent] = await selected.evaluate(element => {
        const style = getComputedStyle(element)
        return [style.getPropertyValue('--window-surface'), style.getPropertyValue('--colorCompoundBrandBackground')]
      })
      const dropdownColor = await colorPicker.evaluate(element => getComputedStyle(element.closest('.fui-Dropdown')).backgroundColor)
      assert.match(windowColor, /^#([a-f\d]{2})\1\1$/i)
      assert.match(dropdownColor, /^rgb\((\d+), \1, \1\)$/, 'the dropdown fill must be neutral')
      surfaces.add(JSON.stringify([windowColor, dropdownColor]))
      accents.add(accent)
    }
    assert.equal(surfaces.size, 1)
    assert.equal(accents.size, 3)
    palettes.add([...surfaces][0])
  }
  assert.equal(palettes.size, 2)
}

const fixture = (scenario, dashboardUrl, systemLanguage, version, updateVersion) => {
  const profiles = scenario === 'empty' ? [] : [{ id: 'home', name: 'Home profile with a long name that must fit a narrow desktop window', url: 'https://example.invalid/home' }]
  if (scenario === 'ready') profiles.push({ id: 'other', name: 'Other profile', url: 'https://example.invalid/other' })
  if (scenario === 'replacement') profiles.push(...Array.from({ length: 32 }, (_, index) => ({
    id: `extra-${index}`, name: `Extra profile ${index + 1}`, url: `https://example.invalid/extra-${index}`,
  })))
  const state = {
    running: false, coreBusy: false, coreExists: scenario !== 'missing', profileReady: profiles.length > 0 && scenario !== 'missing',
    startupStatus: null, serviceFailure: null, elevated: false, permissionPending: scenario === 'snapshot-race',
    autostart: scenario === 'snapshot-race', proxyError: scenario === 'recovery' ? 'Proxy recovery failed' : null,
    programUpdatesEnabled: scenario !== 'review',
    localVersion: '1.14.3', profiles, activeProfile: profiles[0] ?? null, sysProxy: true, tunMode: false,
    autoConnectState: 'off', closeBehavior: 'ask', themeMode: 'light', colorScheme: scenario === 'appearance' ? 'pink' : 'blue', logLevel: '', logToFile: true,
    inboundOverride: {
      editable: scenario !== 'inbound-forced-off' && scenario !== 'inbound-fixed',
      enabled: scenario !== 'inbound-forced-off' && scenario !== 'inbound-default-off',
      restartRequired: false,
    },
  }
  let startOnBoot = false
  let failNextAdd = scenario === 'replacement'
  let unrestricted = false
  let maximized = false
  let override = '{"custom":true}'
  let runningWithOverride = state.inboundOverride?.enabled ?? true
  const emit = (event, payload) => window.__TAURI_INTERNALS__.invoke('plugin:event|emit', { event, payload })
  const calls = []
  const profileMutations = []
  const addIds = []
  window.desktopTest = { calls, emit, profileMutations, addIds, state }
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
      case 'get_init_data': {
        if (scenario === 'init-failed' && !window.desktopTest.retryInit) throw new Error('Initialization failed')
        const snapshot = structuredClone(state)
        if (scenario === 'snapshot-race') await new Promise(resolve => { window.desktopTest.finishSnapshot = resolve })
        return snapshot
      }
      case 'get_system_ui_language': return systemLanguage
      case 'get_app_log': return '[INFO] Application started\n'
      case 'get_dashboard_panel': return window.desktopTest.dashboard ?? { state: 'ready', url: dashboardUrl, managed: false }
      case 'get_managed_dashboard_secret': return 'managed-fixture-key'
      case 'open_dashboard': return undefined
      case 'get_unrestricted_ports': return ['ready', 'inbound-forced-off'].includes(scenario) && args.id === 'home' ? unrestricted : null
      case 'set_inbound_override':
        if (!state.inboundOverride?.editable || window.desktopTest.failInboundOverride) throw new Error('Could not save inbound override')
        state.inboundOverride = { ...state.inboundOverride, enabled: args.enabled, restartRequired: state.running && runningWithOverride !== args.enabled }
        return structuredClone(state.inboundOverride)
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
        runningWithOverride = state.inboundOverride?.enabled ?? true
        if (state.inboundOverride) state.inboundOverride.restartRequired = false
        await emit('status', true)
        await emit('core-busy', false)
        return 'Success'
      case 'get_product_version': return version
      case 'check_program_update': {
        if (scenario === 'app-update') {
          await new Promise(resolve => { window.desktopTest.finishCheck = resolve })
          return { version: updateVersion, changelog: '## New in Sing Man\n\n' + 'Release notes fixture.\n\n'.repeat(20) }
        }
        if (scenario === 'manual-app-update') {
          if (window.desktopTest.holdCheck) await new Promise(resolve => { window.desktopTest.finishCheck = resolve })
          if (!window.desktopTest.newVersion) throw new Error('Update check failed')
        }
        return window.desktopTest.newVersion ? { version: updateVersion, changelog: '' } : { version, changelog: '' }
      }
      case 'update_program':
        await emit('download-progress', 40)
        await new Promise(resolve => { window.desktopTest.finishInstall = resolve })
        throw new Error('App install failed')
      case 'check_update': return { version: 'v1.15.0' }
      case 'update_kernel':
        await emit('download-progress', 50)
        if (scenario === 'missing' && !window.desktopTest.retryKernel) throw new Error('Kernel download failed')
        await new Promise(resolve => { window.desktopTest.finishKernel = resolve })
        state.coreExists = true
        state.localVersion = '1.15.0'
        return 'Success'
      case 'get_start_on_boot': return startOnBoot
      case 'set_start_on_boot': startOnBoot = args.enabled; return startOnBoot
      case 'set_auto_connect': state.autoConnectState = args.state; return 'Success'
      case 'set_log_config': state.logLevel = args.level; state.logToFile = args.toFile; return 'Success'
      case 'get_preferences': {
        const saved = localStorage.getItem('sing-man.fixture.preferences')
        return saved ? JSON.parse(saved) : { themeMode: state.themeMode, colorScheme: state.colorScheme, language: 'system' }
      }
      case 'save_preferences': {
        if (window.desktopTest.failPreferences) throw new Error('Could not save appearance settings')
        const { themeMode, colorScheme } = args.preferences
        state.themeMode = themeMode
        state.colorScheme = colorScheme
        localStorage.setItem('sing-man.fixture.preferences', JSON.stringify(args.preferences))
        return undefined
      }
      case 'add_profile': {
        addIds.push(args.id)
        if (failNextAdd) {
          failNextAdd = false
          throw new Error('Subscription download failed')
        }
        const profile = { id: args.id, name: args.name, url: args.url }
        state.profiles.push(profile)
        if (!state.activeProfile) { state.activeProfile = profile; state.profileReady = true }
        return profile
      }
      case 'select_profile':
        profileMutations.push(command)
        if (scenario === 'replacement') await new Promise(resolve => { window.desktopTest.finishSwitch = resolve })
        if (window.desktopTest.failSwitch) return 'Could not switch profile'
        state.activeProfile = state.profiles.find(profile => profile.id === args.id)
        state.profileReady = Boolean(state.activeProfile)
        return 'Success'
      case 'edit_profile': {
        const target = state.profiles.find(profile => profile.id === args.id)
        Object.assign(target, { name: args.name, url: args.url })
        if (state.activeProfile?.id === args.id) state.activeProfile = target
        return 'Success'
      }
      case 'delete_profile':
        if (state.activeProfile?.id === args.id) {
          if (state.running) throw new Error('Stop sing-box to delete the selected profile')
          state.activeProfile = null
          state.profileReady = false
        }
        profileMutations.push(command)
        state.profiles = state.profiles.filter(profile => profile.id !== args.id)
        return undefined
      case 'recover_system_proxy': state.proxyError = null; return undefined
      case 'read_profile_configuration': return { filename: `${args.id}.json`, content: '{"fixture":true}' }
      case 'save_mode':
        if (window.desktopTest.pauseModeSave) await new Promise(resolve => { window.desktopTest.finishModeSave = resolve })
        else await new Promise(resolve => setTimeout(resolve, 180))
        if (window.desktopTest.failModeSave) return 'Mode save failed'
        state.tunMode = args.tunMode
        state.sysProxy = args.sysProxy
        return 'Success'
      case 'set_service_running':
      case 'apply_state': {
        const running = command === 'set_service_running' ? args.running : Boolean(args.targetTun || args.targetProxy)
        const target = command === 'apply_state' ? args : {
          targetTun: running && state.inboundOverride?.enabled !== false && state.tunMode,
          targetProxy: running && state.inboundOverride?.enabled !== false && state.sysProxy,
        }
        window.desktopTest.appliedMode = target
        if (state.startupStatus) {
          state.startupStatus = null
          await emit('startup-status', null)
        }
        if (command === 'apply_state' && window.desktopTest.pauseModeApply) {
          state.coreBusy = true
          await emit('core-busy', true)
          await emit('core-restarting')
          state.running = false
          await emit('status', false)
          await new Promise(resolve => { window.desktopTest.finishModeApply = resolve })
          state.running = true
          state.tunMode = target.targetTun
          state.sysProxy = target.targetProxy
          await emit('status', true)
          state.coreBusy = false
          await emit('core-busy', false)
          window.desktopTest.emitModeSync = () => emit('state-sync', { tunMode: state.tunMode, sysProxy: state.sysProxy })
          return 'Success'
        }
        if (state.running && target.targetTun && target.targetProxy) {
          await new Promise(resolve => setTimeout(resolve, 150))
          await emit('state-sync', { tunMode: false, sysProxy: true })
          return 'Error: Mode change failed'
        }
        if (target.targetTun && !state.elevated) {
          state.permissionPending = true
          await emit('permission-required', { pending: true, prompt: true })
          throw { code: 'permission_required' }
        }
        state.coreBusy = true
        await emit('core-busy', true)
        await emit(running ? 'core-starting' : 'core-stopping')
        await new Promise(resolve => setTimeout(resolve, 100))
        state.running = running
        runningWithOverride = state.inboundOverride?.enabled ?? true
        if (state.inboundOverride) state.inboundOverride.restartRequired = false
        await emit('status', state.running)
        state.coreBusy = false
        await emit('core-busy', false)
        return state.running ? 'Success' : 'Stopped'
      }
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
const fixtureScript = (scenario, language = 'en') =>
  `${mock}\n(${fixture.toString()})(...${JSON.stringify([scenario, dashboardUrl, language, appVersion, updateVersion])})`
let browser
let webServer
try {
  browser = await chromium.launch({ channel: process.env.SING_MAN_BROWSER || 'msedge' })
  for (const scenario of scenarios) {
    const page = await browser.newPage({ viewport: { width: 1040, height: 720 }, reducedMotion: 'reduce' })
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.addInitScript(fixtureScript(scenario))
    await page.goto(url)
    const button = name => page.getByRole('button', { name, exact: true })
    const tab = name => page.getByRole('tab', { name, exact: true })
    const sheet = page.getByRole('dialog', { name: 'Service controls' })
    const profileCard = sheet.getByRole('region', { name: 'Profile', exact: true })
    const toggle = page.getByRole('switch', { name: 'sing-box service' })
    const cards = page.locator('.settings-page > .settings-card')
    await page.waitForFunction(() => window.desktopTest.calls.includes('frontend_ready'))
    assert.equal(await page.title(), 'Sing Man')
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 1040)

    if (scenario === 'empty') {
      await button('Add profile').click()
      const dialog = page.getByRole('dialog', { name: 'Add profile' })
      await dialog.getByRole('textbox', { name: 'Name' }).waitFor()
      assert.equal(await page.getByRole('dialog').count(), 1)
    } else if (scenario === 'missing') {
      await page.waitForFunction(() => window.desktopTest.calls.includes('set_window_theme'))
      assert.equal(await page.locator('[data-native-mica]').count(), 0)
      await button('Download sing-box').click()
      await page.getByText('Download failed', { exact: true }).waitFor()
      await page.evaluate(() => { window.desktopTest.retryKernel = true })
      await button('Retry download').click()
      await page.getByRole('heading', { name: 'Downloading sing-box…' }).waitFor()
      await page.getByRole('progressbar', { name: 'Kernel download' }).waitFor()
      await page.waitForFunction(() => typeof window.desktopTest.finishKernel === 'function')
      await page.evaluate(() => window.desktopTest.finishKernel())
      await button('Update profile').waitFor()
    } else if (scenario === 'recovery') {
      await button('Recover system proxy').click()
      await page.getByRole('heading', { name: 'Ready to start' }).waitFor()
      await button('Service controls').click()
      await profileCard.getByRole('button', { name: 'Add profile' }).click()
      const profiles = page.getByRole('dialog', { name: 'Add profile' })
      await sheet.waitFor({ state: 'hidden' })
      await profiles.getByRole('textbox', { name: 'Name', exact: true }).fill('Second profile')
      await profiles.getByRole('textbox', { name: 'Subscription URL' }).fill('https://example.invalid/second')
      await profiles.getByRole('button', { name: 'Save', exact: true }).click()
      await profiles.waitFor({ state: 'hidden' })
      assert.equal(await page.evaluate(() => window.desktopTest.state.profiles.at(-1).name), 'Second profile')
      assert.equal(await page.evaluate(() => window.desktopTest.state.running), false)
    } else if (scenario === 'replacement') {
      await button('Service controls').click()
      await sheet.getByRole('button', { name: 'Settings', exact: true }).click()
      await button('Add profile').click()
      const profiles = page.getByRole('dialog', { name: 'Add profile' })
      await profiles.getByRole('textbox', { name: 'Name', exact: true }).fill('Replacement')
      await profiles.getByRole('textbox', { name: 'Subscription URL' }).fill('https://example.invalid/replacement')
      await profiles.getByRole('button', { name: 'Save', exact: true }).click()
      await profiles.getByText('Subscription download failed', { exact: true }).waitFor()
      assert.deepEqual(await page.evaluate(() => window.desktopTest.profileMutations), [])
      assert.equal(await page.evaluate(() => window.desktopTest.state.activeProfile.id), 'home')
      await profiles.getByRole('button', { name: 'Save', exact: true }).click()
      await profiles.waitFor({ state: 'hidden' })
      assert.equal(await page.evaluate(() => new Set(window.desktopTest.addIds).size), 1)
      await page.setViewportSize({ width: 320, height: 350 })
      const chooser = page.getByRole('combobox', { name: 'Profile' })
      for (const fail of [true, false]) {
        await page.evaluate(value => { window.desktopTest.failSwitch = value; window.desktopTest.finishSwitch = undefined }, fail)
        await chooser.click()
        assert(await page.getByRole('listbox').evaluate(list => list.scrollHeight > list.clientHeight && list.getBoundingClientRect().height <= innerHeight / 2))
        await page.getByRole('option', { name: 'Replacement' }).click()
        await page.getByText('Switching profile…').waitFor()
        assert.match(await chooser.textContent(), /Home profile/)
        await page.waitForFunction(() => typeof window.desktopTest.finishSwitch === 'function')
        await page.evaluate(() => window.desktopTest.finishSwitch())
        if (fail) await page.getByText('Could not switch profile', { exact: true }).waitFor()
      }
      await chooser.getByText('Replacement', { exact: true }).waitFor()
      await toggle.click()
      await toggle.and(page.locator(':checked')).waitFor()
      assert(await page.getByRole('tabpanel').getByRole('button', { name: 'Delete profile', exact: true }).isDisabled())
      await toggle.click()
      await toggle.and(page.locator(':not(:checked)')).waitFor()
      await button('Service controls').click()
      await profileCard.getByRole('button', { name: 'Delete profile' }).click()
      const remove = page.getByRole('dialog', { name: 'Delete profile?' })
      await remove.waitFor()
      await sheet.waitFor({ state: 'hidden' })
      await remove.getByText('Replacement', { exact: true }).waitFor()
      assert.equal(await remove.getByRole('radio').count(), 0)
      const confirmDelete = remove.getByRole('button', { name: 'Delete', exact: true })
      await page.mouse.move(0, 0)
      const [deleteBackground, deleteText] = await confirmDelete.evaluate(button => {
        const style = getComputedStyle(button)
        return [style.backgroundColor, style.color]
      })
      assert(['rgb(197, 15, 31)', 'rgb(177, 14, 28)'].includes(deleteBackground), 'Delete uses the danger fill')
      assert.equal(deleteText, 'rgb(255, 255, 255)')
      await confirmDelete.click()
      await remove.waitFor({ state: 'hidden' })
      await button('Service controls').and(page.locator(':focus')).waitFor()
      await chooser.getByText('Choose a profile').waitFor()
      assert.equal(await page.evaluate(() => window.desktopTest.state.activeProfile), null)
      assert(await page.evaluate(() => window.desktopTest.state.profiles.some(profile => profile.id === 'home')))
      assert.deepEqual(await page.evaluate(() => window.desktopTest.profileMutations), ['select_profile', 'select_profile', 'delete_profile'])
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
      await expectServiceDimensions(sheet, 32, 424)
      assert.equal(await profileCard.locator('.service-card-heading').getByRole('button', { name: 'Add profile' }).count(), 1)
      const profileActions = profileCard.locator('.profile-actions').getByRole('button')
      assert.deepEqual(await profileActions.evaluateAll(buttons => buttons.map(button => button.getAttribute('aria-label'))), ['Edit profile', 'Delete profile', 'Update profile'])
      assert.deepEqual(await profileActions.evaluateAll(buttons => buttons.slice(1).map((button, index) =>
        Math.round(button.getBoundingClientRect().left - buttons[index].getBoundingClientRect().right))), [4, 4])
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
      await expectDropdownSelection(page.getByRole('listbox'), /^Home profile/)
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
      await page.locator('.service-dashboard').click({ position: { x: 24, y: 164 } })
      await sheet.waitFor({ state: 'hidden' })
      await button('Service controls').click()
      await page.evaluate(() => window.desktopTest.emit('core-busy', true))
      for (const control of [button('Update profile'), button('Edit profile'), profileCard.getByRole('combobox')]) {
        await control.and(page.locator(':disabled, [aria-disabled="true"]')).waitFor()
      }
      await page.evaluate(() => window.desktopTest.emit('core-busy', false))
      await button('Update profile').and(page.locator(':enabled:not([aria-disabled="true"])')).waitFor()
      await page.setViewportSize({ width: 641, height: 480 })
      await expectServiceDimensions(sheet, 32, 424)
      for (const viewport of [{ width: 640, height: 480 }, { width: 400, height: 480 }, { width: 320, height: 350 }]) {
        await page.setViewportSize(viewport)
        await page.waitForFunction(() => {
          const sheet = document.querySelector('.service-sheet-bottom')
          return sheet && Math.abs(sheet.getBoundingClientRect().bottom - innerHeight) < 2
        })
        assert.equal(await sheet.getAttribute('aria-modal'), 'true')
        await expectProfileLayout(profileCard)
        await expectServiceDimensions(sheet, 32, viewport.width)
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), viewport.width)
      }
      await page.emulateMedia({ forcedColors: 'active' })
      await expectProfileLayout(profileCard)
      await page.keyboard.press('Escape')
      await sheet.waitFor({ state: 'hidden' })
      await button('Service controls').and(page.locator(':focus')).waitFor()
      await page.emulateMedia({ forcedColors: 'none' })
      await button('Service controls').press('Enter')
      await profileCard.getByRole('combobox').and(page.locator(':focus')).waitFor()
      await button('Edit profile').press('Enter')
      const quickEditor = page.getByRole('dialog', { name: /^Home profile .* · Edit subscription$/ })
      await quickEditor.waitFor()
      await sheet.waitFor({ state: 'hidden' })
      await quickEditor.getByRole('button', { name: 'Cancel', exact: true }).click()
      await quickEditor.waitFor({ state: 'hidden' })
      await button('Service controls').and(page.locator(':focus')).waitFor()
      await button('Service controls').click()
      await sheet.getByRole('button', { name: 'Settings', exact: true }).click()
      const profilesCard = page.getByRole('heading', { name: 'Profiles', exact: true }).locator('xpath=ancestor::section[1]')
      const previewProfile = profilesCard.getByRole('button', { name: 'Preview configuration', exact: true })
      await previewProfile.click()
      const previewDialog = page.getByRole('dialog', { name: /^Home profile .* · Preview$/ })
      await previewDialog.getByText('{"fixture":true}').waitFor()
      await sheet.waitFor({ state: 'hidden' })
      assert.equal(await page.getByRole('dialog').count(), 1)
      assert.equal(await previewDialog.getByText('home.json', { exact: true }).count(), 0)
      await previewDialog.locator('input[type=file]').setInputFiles({ name: 'local.json', mimeType: 'application/json', buffer: Buffer.from('{"local":true}') })
      await previewDialog.getByText('Local file', { exact: true }).waitFor()
      await page.keyboard.press('Escape')
      await previewDialog.waitFor({ state: 'hidden' })
      await previewProfile.and(page.locator(':focus')).waitFor()
      const editProfile = profilesCard.getByRole('button', { name: 'Edit profile', exact: true })
      await editProfile.click()
      const profileEditor = page.getByRole('dialog', { name: /^Home profile .* · Edit subscription$/ })
      await page.waitForFunction(() => document.querySelector('.configuration-dialog-edit')?.getAnimations({ subtree: true }).every(animation => animation.playState !== 'running'))
      const footer = await profileEditor.locator('.product-dialog-footer').boundingBox()
      assert(footer.y + footer.height <= 350, 'the profile editor footer fits in the short viewport')
      await page.evaluate(() => {
        Object.defineProperties(window.visualViewport, { height: { value: 205, configurable: true }, offsetTop: { value: 38, configurable: true } })
        window.visualViewport.dispatchEvent(new Event('resize'))
      })
      await profileEditor.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
      const keyboardFooter = await profileEditor.locator('.product-dialog-footer').boundingBox()
      const keyboardSurface = await profileEditor.evaluate(surface => {
        const css = getComputedStyle(surface)
        return { max: css.maxHeight, top: css.top, bottom: css.bottom, viewportHeight: css.getPropertyValue('--visual-viewport-height') }
      })
      assert(keyboardFooter.y + keyboardFooter.height <= 243, `the editor footer remains above a simulated keyboard (${JSON.stringify({ keyboardFooter, keyboardSurface })})`)
      await page.evaluate(() => {
        Reflect.deleteProperty(window.visualViewport, 'height'); Reflect.deleteProperty(window.visualViewport, 'offsetTop')
        window.visualViewport.dispatchEvent(new Event('resize'))
      })
      await profileEditor.getByRole('textbox', { name: 'Name' }).fill('Renamed Home')
      await page.keyboard.press('Escape')
      await profileEditor.getByText('Unsaved changes').waitFor()
      assert.equal(await page.getByRole('dialog').count(), 1)
      await profileEditor.getByRole('button', { name: 'Keep editing' }).click()
      await profileEditor.getByRole('button', { name: 'Save' }).click()
      await profileEditor.waitFor({ state: 'hidden' })
      await editProfile.and(page.locator(':focus')).waitFor()
      await profilesCard.getByRole('combobox').getByText('Renamed Home').waitFor()
      const ports = page.getByRole('switch', { name: 'Proxy all ports' })
      assert(await ports.isChecked(), 'the settings page uses the same port scope as the quick controls')
      await ports.click()
      await ports.and(page.locator(':not(:checked)')).waitFor()
      await page.getByRole('heading', { name: 'Config override' }).locator('xpath=ancestor::section[1]').getByRole('button', { name: 'Edit' }).click()
      const editor = page.getByRole('dialog', { name: 'Edit inbound' })
      await editor.getByRole('tab', { name: 'TUN inbound', exact: true }).waitFor()
      await editor.getByRole('tab', { name: 'Mixed inbound', exact: true }).waitFor()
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
      await sheet.getByText('Dual', { exact: true }).click()
      await sheet.locator('[aria-busy="true"][data-selected="2"]').waitFor()
      assert(await sheet.getByRole('radio', { name: 'Dual (System proxy + TUN)', exact: true }).isChecked())
      assert.equal(await sheet.getByText('System proxy + TUN', { exact: true }).count(), 0)
      await sheet.getByText('Error: Mode change failed', { exact: true }).waitFor()
      assert(await sheet.getByRole('radio', { name: 'System proxy', exact: true }).isChecked())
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
      await page.mouse.move(0, 0)
      await quickPorts.and(page.locator(':enabled:not([aria-disabled="true"])')).waitFor()
      const [switchColor, accentColors] = await sheet.locator('.service-port-row .fui-Switch__indicator').evaluate(track => {
        const style = getComputedStyle(track)
        const color = document.createElement('canvas').getContext('2d')
        color.fillStyle = style.backgroundColor
        return [color.fillStyle, ['', 'Hover'].map(state => style.getPropertyValue(`--colorCompoundBrandBackground${state}`).trim())]
      })
      assert(accentColors.includes(switchColor), `a checked switch uses the accent fill, got ${switchColor}`)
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
      await page.getByRole('heading', { name: 'Ready to start' }).waitFor()
      await button('Service controls').click()
      const modeGroup = sheet.getByRole('radiogroup', { name: 'Mode' })
      await profileCard.evaluate(node => {
        window.quickProfileChanges = 0
        const observer = new MutationObserver(records => { window.quickProfileChanges += records.length })
        observer.observe(node, { attributes: true, childList: true, subtree: true })
      })
      const surface = await sheet.elementHandle()
      await modeGroup.getByRole('radio', { name: 'System proxy', exact: true }).press('ArrowRight')
      await modeGroup.and(page.locator('[aria-busy="true"][data-selected="1"]')).waitFor()
      await page.keyboard.press('ArrowRight')
      await page.waitForFunction(() => window.desktopTest.state.tunMode)
      await modeGroup.and(page.locator('[data-selected="1"]:not([aria-busy="true"])')).waitFor()
      assert(await modeGroup.getByRole('radio', { name: 'Virtual network adapter (TUN)', exact: true }).isChecked())
      assert(await surface.evaluate(node => node.isConnected))
      assert.equal(await page.evaluate(() => window.quickProfileChanges), 0, 'mode switches leave profile controls untouched')
      assert.equal(await page.evaluate(() => window.desktopTest.calls.filter(call => call === 'save_mode').length), 1)
      const slider = await modeGroup.evaluate(node => {
        const style = getComputedStyle(node, '::before')
        const [first, second] = [...node.querySelectorAll('.service-mode-label')].map(label => label.getBoundingClientRect())
        return { duration: parseFloat(style.transitionDuration), x: new DOMMatrix(style.transform).m41, width: parseFloat(style.width),
          border: style.borderTopWidth, shadow: style.boxShadow, marker: style.backgroundImage, first, second }
      })
      assert(slider.duration < 0.001)
      assert(Math.abs(slider.second.left - slider.first.right - 4) < 1)
      assert(Math.abs(slider.x - (slider.second.left - slider.first.left)) < 1)
      assert(Math.abs(slider.width - slider.second.width) < 1)
      assert.equal(slider.border, '0px')
      assert.notEqual(slider.shadow, 'none')
      assert.match(slider.marker, /^linear-gradient\(/)
      await page.emulateMedia({ forcedColors: 'active' })
      assert(await modeGroup.evaluate(node => {
        const style = getComputedStyle(node, '::before')
        return style.forcedColorAdjust === 'none' && style.backgroundImage === 'none' && style.boxShadow === 'none'
      }))
      await page.emulateMedia({ forcedColors: 'none' })
      await page.emulateMedia({ reducedMotion: 'no-preference' })
      assert.equal(await modeGroup.evaluate(node => getComputedStyle(node, '::before').transitionDuration), '0.25s')
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.keyboard.press('Escape')
      await toggle.click()
      const permission = page.getByRole('dialog', { name: 'Administrator permission' })
      await permission.getByText('TUN and Dual require administrator access').waitFor()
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

  async function openScenario(scenario, viewport = { width: 320, height: 350 }) {
    const page = await browser.newPage({ viewport })
    await page.addInitScript(fixtureScript(scenario))
    await page.goto(url)
    return page
  }

  const review = await openScenario('review')
  await review.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await review.getByRole('button', { name: 'Service controls' }).click()
  await review.getByRole('button', { name: 'Settings', exact: true }).click()
  await review.getByRole('tab', { name: 'Application', exact: true }).click()
  const reviewVersion = review.locator('.setting-row').filter({ hasText: 'App version' })
  await reviewVersion.getByText(appVersion, { exact: true }).waitFor()
  assert.equal(await review.evaluate(() => window.desktopTest.calls.includes('check_program_update')), false)
  await review.close()
  console.log('PASS standalone review displays the application version without an update check')

  for (const scenario of ['ready', 'inbound-default-off', 'inbound-forced-off', 'inbound-fixed']) {
    const inboundPage = await openScenario(scenario)
    const power = inboundPage.getByRole('switch', { name: 'sing-box service' })
    const gear = inboundPage.getByRole('button', { name: 'Service controls', exact: true })
    const sheet = inboundPage.getByRole('dialog', { name: 'Service controls' })
    const mode = sheet.getByRole('radiogroup', { name: 'Mode', exact: true })
    const settings = inboundPage.getByRole('tabpanel', { name: 'Configuration' })
    const toggle = settings.getByRole('switch', { name: 'Override inbounds' })
    const edit = settings.getByText('Inbound config', { exact: true })
    const forcedOff = scenario === 'inbound-forced-off'
    const defaultOff = scenario === 'inbound-default-off'
    const enabled = !forcedOff && !defaultOff
    await inboundPage.getByRole('heading', { name: 'Ready to start' }).waitFor()
    await gear.click()
    await sheet.waitFor()
    assert.equal(await mode.count(), Number(enabled))
    if (forcedOff) await sheet.getByRole('switch', { name: 'Proxy all ports' }).waitFor()
    await sheet.getByRole('button', { name: 'Settings', exact: true }).click()
    await settings.waitFor()
    assert.equal(await toggle.count(), Number(!forcedOff && scenario !== 'inbound-fixed'))
    assert.equal(await edit.isVisible(), enabled)
    if (defaultOff) {
      assert(!await toggle.isChecked())
      await toggle.press('Space')
      await edit.waitFor()
      await toggle.and(inboundPage.locator(':focus:checked')).waitFor()
    }
    if (scenario === 'ready') {
      assert(await toggle.isChecked())
      await power.click()
      await power.and(inboundPage.locator(':checked')).waitFor()
      await inboundPage.evaluate(() => { window.desktopTest.failInboundOverride = true })
      await toggle.press('Space')
      await inboundPage.getByText('Could not save inbound override', { exact: true }).waitFor()
      assert(await toggle.isChecked())
      assert(await edit.isVisible())
      await inboundPage.evaluate(() => { window.desktopTest.failInboundOverride = false })
      await toggle.press('Space')
      await edit.waitFor({ state: 'hidden' })
      await toggle.and(inboundPage.locator(':focus:not(:checked)')).waitFor()
      const restart = inboundPage.getByRole('region', { name: 'Sing Man settings' })
      await restart.getByText('Restart to apply changes').waitFor()
      await gear.click()
      await sheet.waitFor()
      assert.equal(await mode.count(), 0)
      await sheet.getByRole('switch', { name: 'Proxy all ports' }).waitFor()
      await sheet.getByRole('button', { name: 'Close service controls' }).click()
      await restart.getByRole('button', { name: 'Restart', exact: true }).click()
      await restart.getByText('Restart to apply changes').waitFor({ state: 'hidden' })
      await power.click()
      await power.and(inboundPage.locator(':not(:checked)')).waitFor()
    }
    if (forcedOff || scenario === 'ready') {
      await power.click()
      await power.and(inboundPage.locator(':checked')).waitFor()
      assert.equal(await inboundPage.evaluate(() => window.desktopTest.calls.filter(call => call === 'set_service_running').length), forcedOff ? 1 : 3)
    }
    await inboundPage.close()
  }
  console.log('PASS inbound override policies, editor visibility, rollback, restart and service start without modes')

  for (const launch of ['page', 'switch', 'failed save']) {
    const modePage = await openScenario('ready', { width: 1040, height: 720 })
    const start = modePage.getByRole('button', { name: 'Start', exact: true })
    const power = modePage.getByRole('switch', { name: 'sing-box service' })
    const modeGroup = modePage.getByRole('radiogroup', { name: 'Mode' })
    await start.waitFor()
    await modePage.evaluate(fail => {
      window.desktopTest.pauseModeSave = true
      window.desktopTest.failModeSave = fail
      window.desktopTest.state.elevated = true
    }, launch === 'failed save')
    await modePage.getByRole('button', { name: 'Service controls', exact: true }).click()
    await modeGroup.getByRole('radio', { name: 'System proxy', exact: true }).press('ArrowRight')
    const saving = modeGroup.and(modePage.locator('[aria-busy="true"][data-selected="1"]'))
    await saving.waitFor()
    assert.notEqual(await saving.evaluate(node => getComputedStyle(node, '::before').boxShadow), 'none')
    assert(await start.isEnabled() && await power.isEnabled(), 'power controls stay usable during a stopped mode save')
    await modePage.waitForFunction(() => typeof window.desktopTest.finishModeSave === 'function')
    if (launch === 'switch') await power.click()
    else await start.click()
    await modePage.getByRole('heading', { name: 'Starting…' }).waitFor({ timeout: 3000 }).catch(async error => {
      const headings = await modePage.getByRole('heading').allTextContents()
      throw new Error(`${launch} start did not queue: ${JSON.stringify(headings)}`, { cause: error })
    })
    assert.equal(await modePage.evaluate(() => window.desktopTest.calls.filter(call => call === 'set_service_running').length), 0)
    await modePage.evaluate(() => window.desktopTest.finishModeSave())
    if (launch === 'failed save') {
      await modePage.getByText('Mode save failed').first().waitFor()
      if (!await modeGroup.isVisible()) await modePage.getByRole('button', { name: 'Service controls', exact: true }).click()
      await modeGroup.and(modePage.locator('[data-selected="0"]:not([aria-busy="true"])')).waitFor()
      assert(await start.isEnabled() && await power.isEnabled())
      assert.equal(await modePage.evaluate(() => window.desktopTest.calls.filter(call => call === 'set_service_running').length), 0)
    } else {
      await power.and(modePage.locator(':checked')).waitFor()
      assert.deepEqual(await modePage.evaluate(() => window.desktopTest.appliedMode), { targetTun: true, targetProxy: false })
      assert.equal(await modePage.evaluate(() => window.desktopTest.calls.filter(call => call === 'set_service_running').length), 1)
    }
    await modePage.close()
  }
  console.log('PASS desktop immediate mode feedback, queued start from both controls and rollback after failed save')
  for (const running of [false, true]) {
    const modePage = await openScenario('ready', { width: 1040, height: 720 })
    const gear = modePage.getByRole('button', { name: 'Service controls', exact: true })
    const sheet = modePage.getByRole('dialog', { name: 'Service controls', exact: true })
    const power = modePage.getByRole('switch', { name: 'sing-box service' })
    await modePage.getByRole('heading', { name: 'Ready to start' }).waitFor()
    if (running) {
      await power.click()
      await power.and(modePage.locator(':checked')).waitFor()
    }
    await gear.click()
    await sheet.getByRole('button', { name: 'Settings', exact: true }).click()
    await modePage.getByRole('tab', { name: 'Configuration', exact: true }).click()
    const panel = modePage.getByRole('tabpanel', { name: 'Configuration', exact: true })
    await panel.getByRole('switch', { name: 'Proxy all ports' }).waitFor()
    await gear.click()
    const modes = sheet.getByRole('radiogroup', { name: 'Mode', exact: true })
    await modes.getByRole('radio', { name: 'System proxy', exact: true }).waitFor()
    const watched = await panel.evaluateHandle(panel => {
      const nodes = [...panel.querySelectorAll('.settings-heading, .setting-switch label, .setting-switch input, [role="combobox"], button')]
      const read = () => nodes.map(node => {
        const { color, backgroundColor } = getComputedStyle(node)
        const { x, y, width, height } = node.getBoundingClientRect()
        return [node.isConnected, node.textContent, node.getAttribute('disabled'), node.getAttribute('aria-disabled'), color, backgroundColor, x, y, width, height]
      })
      return { before: read(), read }
    })
    const assertStable = async () => {
      const { before, after } = await watched.evaluate(({ before, read }) => ({ before, after: read() }))
      assert.deepEqual(after, before, 'Settings controls retain their appearance and layout')
    }
    await modePage.evaluate(running => {
      window.desktopTest.pauseModeApply = running
      window.desktopTest.pauseModeSave = !running
    }, running)
    await modes.getByText('TUN', { exact: true }).click()
    const finish = running ? 'finishModeApply' : 'finishModeSave'
    await modePage.waitForFunction(finish => typeof window.desktopTest[finish] === 'function', finish)
    if (running) await modePage.waitForFunction(() => !window.desktopTest.state.running)
    await assertStable()
    assert(await panel.locator('[data-add-profile]').evaluate(button => {
      button.focus()
      return button !== document.activeElement
    }), 'Configuration controls are blocked while the mode changes')
    await modePage.evaluate(finish => window.desktopTest[finish](), finish)
    await modes.and(modePage.locator(':not([aria-busy="true"])')).waitFor()
    assert(await modes.getByRole('radio', { name: 'Virtual network adapter (TUN)', exact: true }).isChecked())
    if (running) await modePage.evaluate(() => window.desktopTest.emitModeSync())
    await assertStable()
    await watched.dispose()
    await modePage.close()
  }
  console.log('PASS settings layout and control appearance during stopped and running mode changes')
  const statusPage = await openScenario('status')
  const statusButton = name => statusPage.getByRole('button', { name, exact: true })
  const heading = name => statusPage.getByRole('heading', { name, exact: true })
  const emit = (name, payload) => statusPage.evaluate(([name, payload]) => window.desktopTest.emit(name, payload), [name, payload])
  await heading('Ready to start').waitFor()
  assert.equal(await statusButton('View logs').count(), 0)
  await emit('startup-status', 'Detecting')
  await heading('Checking network').waitFor()
  assert.equal(await statusButton('Start').isEnabled(), true)
  await emit('startup-status', 'Standby')
  await emit('status', false)
  await heading('Smart standby').waitFor()
  await statusButton('Start').waitFor()
  await emit('startup-status', 'Net Timeout')
  await emit('status', false)
  await heading('Network check timed out').waitFor()
  await statusButton('Start').waitFor()
  await emit('startup-status', 'Network Unverified')
  await emit('status', false)
  await heading('Could not verify the network').waitFor()
  await statusButton('Start').waitFor()
  await emit('startup-status', null)
  await emit('service-failure', 'startupFailed')
  await emit('status', false)
  await heading('Auto-start failed').waitFor()
  await statusButton('View logs').waitFor()
  await emit('service-failure', 'startFailed')
  await heading('Could not start sing-box').waitFor()
  const [startBox, logsBox] = await Promise.all([statusButton('Start').boundingBox(), statusButton('View logs').boundingBox()])
  assert.deepEqual([startBox.width, startBox.height], [logsBox.width, logsBox.height])
  await statusButton('View logs').press('Enter')
  await statusPage.getByRole('tabpanel', { name: 'Logs', exact: true }).and(statusPage.locator(':focus')).waitFor()
  await statusButton('Back to dashboard').click()
  await emit('service-failure', 'coreExited')
  await heading('sing-box stopped unexpectedly').waitFor()
  await statusButton('View logs').waitFor()
  await statusButton('Service controls').click()
  await statusButton('Settings').click()
  const statusSettings = statusPage.getByRole('region', { name: 'Sing Man settings' })
  await statusSettings.getByText('sing-box stopped unexpectedly', { exact: true }).waitFor()
  await emit('permission-required', { pending: true, prompt: false })
  await statusButton('Authorize').click()
  const permission = statusPage.getByRole('dialog', { name: 'Administrator permission' })
  await permission.getByRole('button', { name: 'Cancel' }).click()
  await permission.waitFor({ state: 'hidden' })
  await statusButton('Authorize').waitFor()
  await emit('permission-required', { pending: false, prompt: false })
  await emit('service-failure', null)
  await statusSettings.getByText('Administrator permission needed').waitFor({ state: 'hidden' })
  await statusButton('Back to dashboard').click()
  await heading('Ready to start').waitFor()
  await statusPage.evaluate(async () => {
    window.desktopTest.state.startupStatus = 'Detecting'
    await window.desktopTest.emit('startup-status', 'Detecting')
  })
  await statusButton('Start').click()
  await statusPage.frameLocator('iframe').getByRole('heading', { name: 'Dashboard fixture' }).waitFor()
  await statusPage.close()

  const initialization = await openScenario('init-failed')
  await initialization.getByRole('heading', { name: 'Could not load Sing Man' }).waitFor()
  assert.equal(await initialization.getByRole('button', { name: 'Dismiss error' }).count(), 0)
  await initialization.evaluate(() => { window.desktopTest.retryInit = true })
  await initialization.getByRole('button', { name: 'Retry', exact: true }).click()
  await initialization.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await initialization.close()
  const race = await openScenario('snapshot-race')
  await race.waitForFunction(() => typeof window.desktopTest.finishSnapshot === 'function')
  await race.evaluate(async () => {
    await window.desktopTest.emit('startup-status', 'Standby')
    window.desktopTest.finishSnapshot()
  })
  await race.getByRole('heading', { name: 'Administrator permission needed' }).waitFor()
  await race.evaluate(() => window.desktopTest.emit('permission-required', { pending: false, prompt: false }))
  await race.getByRole('heading', { name: 'Smart standby' }).waitFor()
  await race.close()
  console.log('PASS persistent service states, authorization cancellation and initialization retry in a short window')

  const panelPage = await openScenario('dashboard')
  await panelPage.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async value => { window.copiedDashboardKey = value } } })
  })
  await panelPage.reload()
  const panelStatus = next => panelPage.evaluate(value => { window.desktopTest.dashboard = value }, next)
  const coreSwitch = panelPage.getByRole('switch', { name: 'sing-box service' })
  await panelPage.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await panelStatus({ state: 'disabled' })
  await panelPage.getByRole('button', { name: 'Start', exact: true }).click()
  await panelPage.getByRole('heading', { name: 'Dashboard disabled' }).waitFor()
  assert(await coreSwitch.isChecked())
  assert.equal(await panelPage.getByRole('button', { name: 'Open in browser' }).count(), 0)
  await coreSwitch.click()
  await panelPage.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await panelStatus({ state: 'browserOnly' })
  await panelPage.getByRole('button', { name: 'Start', exact: true }).click()
  await panelPage.getByRole('button', { name: 'Open in browser' }).click()
  await panelPage.waitForFunction(() => window.desktopTest.calls.includes('open_dashboard'))
  assert.equal(await panelPage.locator('.service-dashboard iframe').count(), 0)
  await coreSwitch.click()
  await panelPage.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await panelStatus({ state: 'unavailable', reason: 'api', canOpenInBrowser: true })
  await panelPage.getByRole('button', { name: 'Start', exact: true }).click()
  const retryPanel = panelPage.getByRole('button', { name: 'Check dashboard again' })
  await retryPanel.waitFor()
  await panelPage.getByRole('heading', { name: 'Could not connect to the dashboard API' }).waitFor()
  assert(await coreSwitch.isChecked())
  const clashUrl = new URL('/ui/', dashboardUrl).href
  let finishDashboard
  const dashboardResponse = new Promise(resolve => { finishDashboard = resolve })
  await panelPage.route(clashUrl, async route => {
    await dashboardResponse
    await route.continue()
  })
  await panelStatus({ state: 'ready', url: clashUrl, managed: false })
  const iframe = panelPage.locator('.service-dashboard iframe')
  const dashboardLoading = panelPage.getByRole('heading', { name: 'Loading dashboard…' })
  try {
    await iframe.waitFor({ state: 'attached' })
    assert.equal(await iframe.isVisible(), false)
    await dashboardLoading.waitFor()
  } finally {
    finishDashboard()
  }
  await iframe.waitFor()
  await dashboardLoading.waitFor({ state: 'hidden' })
  assert.equal(await iframe.getAttribute('src'), clashUrl)
  await coreSwitch.click()
  await panelPage.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await panelStatus({ state: 'loading' })
  await panelPage.getByRole('button', { name: 'Start', exact: true }).click()
  await panelPage.getByRole('heading', { name: 'Waiting for dashboard…' }).waitFor()
  await panelStatus({ state: 'downloading' })
  await panelPage.getByRole('heading', { name: 'Downloading dashboard…' }).waitFor()
  await panelPage.clock.install()
  await panelPage.clock.runFor(16000)
  await panelPage.getByRole('heading', { name: 'Downloading dashboard…' }).waitFor()
  assert.equal(await retryPanel.count(), 0)
  assert(await coreSwitch.isChecked())
  await panelStatus({ state: 'unavailable', reason: 'download', canOpenInBrowser: false })
  await panelPage.clock.runFor(8000)
  await panelPage.getByRole('heading', { name: 'Dashboard download failed' }).waitFor()
  await panelPage.getByRole('button', { name: 'Restart core and retry download' }).waitFor()
  await panelStatus({ state: 'ready', url: dashboardUrl, managed: true })
  await panelPage.clock.runFor(8000)
  await panelPage.getByRole('button', { name: 'Copy dashboard key' }).click()
  await panelPage.waitForFunction(() => window.copiedDashboardKey === 'managed-fixture-key')
  assert.equal(await iframe.getAttribute('src'), dashboardUrl)
  await panelPage.close()
  console.log('PASS dashboard download feedback, automatic recovery, browser fallback, Clash iframe and managed authentication')

  const appearance = await openScenario('appearance', { width: 400, height: 480 })
  const desktopPalette = appearance.locator('#app > .app-provider')
  await desktopPalette.and(appearance.locator('[data-color-scheme="pink"][data-native-mica="windows"]')).waitFor()
  await appearance.getByRole('button', { name: 'Service controls' }).click()
  await appearance.getByRole('button', { name: 'Settings', exact: true }).click()
  await appearance.getByRole('tab', { name: 'Application', exact: true }).click()
  const commonSettings = await appearance.locator('.settings-page h2').allTextContents()
  await appearance.getByRole('switch', { name: 'Run at startup' }).waitFor()
  assert.equal(await appearance.getByRole('switch', { name: 'Startup delay' }).count(), 0)
  await selectAppearance(appearance, desktopPalette)
  await desktopPalette.and(appearance.locator('[data-native-mica="windows"]')).waitFor()
  assert.equal(await desktopPalette.evaluate(element => getComputedStyle(element).backgroundColor), 'rgba(0, 0, 0, 0)')
  await appearance.waitForFunction(() => window.desktopTest.state.themeMode === 'dark' && window.desktopTest.state.colorScheme === 'blue')
  await appearance.emulateMedia({ forcedColors: 'active' })
  const paletteChooser = appearance.getByRole('combobox', { name: 'Color scheme' })
  await paletteChooser.press('Space')
  await appearance.getByRole('option', { name: 'Pink', exact: true }).waitFor()
  await appearance.keyboard.press('Escape')
  await paletteChooser.and(appearance.locator(':focus')).waitFor()
  await appearance.close()
  console.log('PASS desktop palettes, persistence, Mica and high-contrast keyboard selection')

  const update = await openScenario('app-update')
  const versionDialog = update.getByRole('dialog', { name: 'Update Sing Man' })
  await update.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await update.getByRole('button', { name: 'Close', exact: true }).click()
  const exitOptions = update.getByRole('dialog', { name: 'Exit options' })
  await exitOptions.waitFor()
  await update.waitForFunction(() => typeof window.desktopTest.finishCheck === 'function')
  await update.evaluate(() => window.desktopTest.finishCheck())
  await update.locator('.service-update-dot').waitFor()
  assert.equal(await versionDialog.count(), 0)
  await exitOptions.getByRole('button', { name: 'Cancel' }).click()
  await versionDialog.getByRole('heading', { name: 'New in Sing Man' }).waitFor()
  await versionDialog.getByText('Sing Man will restart after the update.').waitFor()
  assert.equal(await update.getByRole('dialog').count(), 1)
  const dialogBox = await versionDialog.boundingBox()
  assert(dialogBox.x >= 0 && dialogBox.y >= 0 && dialogBox.x + dialogBox.width <= 320 && dialogBox.y + dialogBox.height <= 350)
  await versionDialog.getByRole('button', { name: 'Later' }).click()
  await versionDialog.waitFor({ state: 'hidden' })
  await update.getByRole('heading', { name: 'Ready to start' }).waitFor()
  await update.getByRole('button', { name: 'Service controls' }).click()
  await update.getByRole('button', { name: 'Settings', exact: true }).click()
  await update.getByRole('tab', { name: 'Application', exact: true, selected: true }).waitFor()
  await update.getByRole('button', { name: `View update ${updateVersion}`, exact: true }).click()
  await versionDialog.getByRole('button', { name: 'Update now' }).click()
  await update.getByRole('progressbar', { name: 'Application download' }).waitFor()
  await update.waitForFunction(() => typeof window.desktopTest.finishInstall === 'function')
  await update.evaluate(() => window.desktopTest.finishInstall())
  await update.getByText('Update failed', { exact: true }).waitFor()
  await update.getByRole('button', { name: 'Retry', exact: true }).waitFor()
  assert.equal(await update.getByRole('button', { name: 'Dismiss error' }).count(), 0)
  const kernelRow = update.locator('.setting-row').filter({ hasText: 'Kernel version' })
  const checkKernel = kernelRow.getByRole('button', { name: 'Check for updates', exact: true })
  await update.evaluate(() => window.desktopTest.emit('status', true))
  await checkKernel.click()
  const installKernel = kernelRow.getByRole('button', { name: 'Update to v1.15.0', exact: true })
  await installKernel.waitFor()
  assert.equal(await kernelRow.getByText('Updating restarts sing-box.', { exact: true }).count(), 0)
  await installKernel.click()
  await kernelRow.getByRole('progressbar', { name: 'Kernel download' }).waitFor()
  assert.equal(await update.getByRole('dialog').count(), 0)
  await update.waitForFunction(() => typeof window.desktopTest.finishKernel === 'function')
  await update.evaluate(() => window.desktopTest.finishKernel())
  await kernelRow.getByText('1.15.0', { exact: true }).waitFor()
  await checkKernel.click()
  const latestKernel = kernelRow.getByRole('button', { name: 'Latest', exact: true })
  await latestKernel.waitFor()
  assert.equal(await kernelRow.locator('.version-details > [role="status"]').getAttribute('class'), 'version-announcement')
  const kernelChecks = () => update.evaluate(() => window.desktopTest.calls.filter(call => call === 'check_update').length)
  const beforeRecheck = await kernelChecks()
  await latestKernel.press('Enter')
  assert.equal(await kernelChecks(), beforeRecheck + 1)
  await update.close()

  const manualUpdate = await openScenario('manual-app-update', { width: 1040, height: 720 })
  await manualUpdate.getByRole('button', { name: 'Service controls' }).click()
  await manualUpdate.getByRole('button', { name: 'Settings', exact: true }).click()
  await manualUpdate.getByRole('tab', { name: 'Application', exact: true }).click()
  const appRow = manualUpdate.locator('.setting-row').filter({ hasText: 'App version' })
  const checkApp = appRow.getByRole('button', { name: 'Check for updates', exact: true })
  const checkCalls = () => manualUpdate.evaluate(() => window.desktopTest.calls.filter(call => call === 'check_program_update').length)
  await checkApp.waitFor()
  const checksBefore = await checkCalls()
  const checkWidth = (await checkApp.boundingBox()).width
  await manualUpdate.evaluate(() => { window.desktopTest.holdCheck = true })
  await checkApp.press('Enter')
  const checking = appRow.getByRole('button', { name: 'Checking…', exact: true })
  await checking.and(manualUpdate.locator(':focus[aria-busy="true"][aria-disabled="true"]')).waitFor()
  assert.equal((await checking.boundingBox()).width, checkWidth)
  await checking.press('Enter')
  assert.equal(await checkCalls(), checksBefore + 1)
  await manualUpdate.evaluate(() => { window.desktopTest.holdCheck = false; window.desktopTest.finishCheck() })
  await appRow.getByText('Update check failed', { exact: true }).waitFor()
  const retryApp = appRow.getByRole('button', { name: 'Retry', exact: true })
  await retryApp.and(manualUpdate.locator(':focus')).waitFor()
  const [summary, status, retry] = await Promise.all([
    appRow.locator('.version-summary').boundingBox(), appRow.getByRole('status').boundingBox(), retryApp.boundingBox(),
  ])
  assert(Math.abs(summary.y - retry.y) <= 1 && status.y >= summary.y + summary.height)
  await manualUpdate.evaluate(() => { window.desktopTest.newVersion = true })
  await retryApp.click()
  await manualUpdate.getByRole('dialog', { name: 'Update Sing Man' }).getByText('Release notes unavailable').waitFor()
  await manualUpdate.close()
  console.log('PASS automatic and manual app update prompts, dialog sequencing, deferral, progress and in-page kernel update')

  const animated = await browser.newPage({ viewport: { width: 400, height: 480 }, reducedMotion: 'no-preference' })
  await animated.addInitScript(fixtureScript('ready'))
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
  await chinese.addInitScript(fixtureScript('ready', 'zh-Hans'))
  await chinese.goto(url)
  await chinese.locator('html[lang="zh-Hans"]').waitFor()
  const chineseGear = chinese.getByRole('button', { name: '服务控制' })
  await chineseGear.tap()
  const chineseSheet = chinese.getByRole('dialog', { name: '服务控制' })
  await expectServiceDimensions(chineseSheet, 44, 320)
  const chineseModeRow = chineseSheet.locator('.service-mode-row')
  const chineseLabels = chineseModeRow.locator('.service-mode-label')
  assert.deepEqual(await chineseLabels.allTextContents(), ['系统代理', '虚拟网卡', '组合模式'])
  const chineseSegments = await chineseLabels.evaluateAll(labels => labels.map(label => {
    const text = document.createRange()
    text.selectNodeContents(label)
    return { lines: text.getClientRects().length, width: label.getBoundingClientRect().width }
  }))
  assert(chineseSegments.every(segment => segment.lines === 1 && Math.abs(segment.width - chineseSegments[0].width) < 1),
    `equal-width Chinese labels fit on one line: ${JSON.stringify(chineseSegments)}`)
  assert.equal(await chineseModeRow.locator('[title], [role="tooltip"], [aria-describedby]').count(), 0)
  await chineseModeRow.getByText('组合模式', { exact: true }).tap()
  const chineseDual = chineseModeRow.getByRole('radio', { name: '组合模式 (系统代理＋虚拟网卡)', exact: true })
  await chineseDual.and(chinese.locator(':checked')).waitFor()
  await chineseModeRow.locator('[data-selected="2"]:not([aria-busy])').waitFor()
  assert.equal(await chineseModeRow.getByText('系统代理＋虚拟网卡', { exact: true }).count(), 0)
  assert(await chinese.evaluate(() => window.desktopTest.state.tunMode && window.desktopTest.state.sysProxy))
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
  const chineseConfiguration = chinese.getByRole('tabpanel', { name: '配置', exact: true })
  await chineseConfiguration.getByRole('switch', { name: '代理所有端口' }).waitFor()
  await chineseConfiguration.getByRole('heading', { name: '配置覆盖' }).locator('xpath=ancestor::section[1]').getByRole('button', { name: '编辑' }).click()
  const chineseEditor = chinese.getByRole('dialog', { name: '编辑入站配置' })
  await chineseEditor.getByRole('tab', { name: 'TUN 入站', exact: true }).waitFor()
  await chineseEditor.getByRole('tab', { name: 'Mixed 入站', exact: true }).waitFor()
  await chineseEditor.getByRole('button', { name: '取消', exact: true }).click()
  await chineseEditor.waitFor({ state: 'hidden' })
  const logLevel = chineseConfiguration.getByRole('combobox', { name: '日志级别' })
  const logOptions = chinese.getByRole('listbox')
  await logLevel.click()
  await expectDropdownSelection(logOptions, 'Default')
  assert.deepEqual(await logOptions.getByRole('option').allTextContents(), ['Default', 'trace', 'debug', 'info', 'warn', 'error', 'fatal', 'panic'])
  await logOptions.getByRole('option', { name: 'warn', exact: true }).click()
  await logLevel.getByText('warn', { exact: true }).waitFor()
  assert.equal(await chinese.evaluate(() => window.desktopTest.state.logLevel), 'warn')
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
  const portPage = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: 'en-US', reducedMotion: 'reduce' })
  const browserUrl = `http://127.0.0.1:${webServer.httpServer.address().port}/`
  await portPage.goto(browserUrl)
  const webStart = portPage.getByRole('button', { name: 'Start', exact: true })
  const webPower = portPage.getByRole('switch', { name: 'sing-box service' })
  await webStart.waitFor()
  await portPage.getByRole('button', { name: 'Service controls', exact: true }).click()
  const webPorts = portPage.getByRole('switch', { name: 'Proxy all ports' })
  await webPorts.click()
  await webPorts.and(portPage.locator('[aria-busy="true"]')).waitFor()
  assert(await webStart.isEnabled() && await webPower.isEnabled())
  await webStart.press('Enter')
  await webPower.and(portPage.locator(':checked')).waitFor()
  await portPage.keyboard.press('Escape')
  await portPage.getByRole('button', { name: 'Service controls', exact: true }).click()
  const serviceControls = portPage.getByRole('dialog', { name: 'Service controls' })
  const updateSource = serviceControls.getByRole('button', { name: 'Update profile' })
  await updateSource.click()
  await updateSource.getByText('Updating...', { exact: true }).waitFor()
  await updateSource.getByText('Just now', { exact: true }).waitFor()
  await serviceControls.getByRole('button', { name: 'Settings', exact: true }).click()
  const portSettings = portPage.getByRole('tabpanel', { name: 'Configuration' })
  await portSettings.getByRole('button', { name: 'Update profile' }).getByText('Just now', { exact: true }).waitFor()
  const savedPorts = portSettings.getByRole('switch', { name: 'Proxy all ports' })
  await savedPorts.waitFor()
  assert(await savedPorts.isChecked())
  assert.equal(await portSettings.getByRole('button', { name: 'Restore previous', exact: true }).count(), 0)
  assert.equal(await portPage.getByRole('switch', { name: 'Override inbounds' }).count(), 0)
  assert.equal(await portPage.getByText('Inbound config', { exact: true }).count(), 0)
  await portPage.close()
  console.log('PASS shared WebUI port override and queued start')
  const touchWeb = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: 'en-US', hasTouch: true, reducedMotion: 'reduce' })
  await touchWeb.goto(browserUrl)
  assert(await touchWeb.evaluate(() => matchMedia('(pointer: coarse)').matches))
  await touchWeb.getByRole('button', { name: 'Service controls', exact: true }).tap()
  const touchSheet = touchWeb.getByRole('dialog', { name: 'Service controls' })
  await touchSheet.getByRole('combobox', { name: 'Profile' }).and(touchWeb.locator(':enabled')).waitFor()
  await expectServiceDimensions(touchSheet, 44, 424)
  await touchWeb.close()
  const webPage = await browser.newPage({ viewport: { width: 360, height: 540 }, locale: 'de-DE', reducedMotion: 'reduce' })
  await webPage.goto(browserUrl)
  const darkReaderLock = webPage.locator('head meta[name="darkreader-lock"]')
  await webPage.emulateMedia({ colorScheme: 'dark' })
  await darkReaderLock.waitFor({ state: 'attached' })
  assert.equal(await webPage.locator('html').evaluate(node => getComputedStyle(node).colorScheme), 'dark')
  await webPage.emulateMedia({ colorScheme: 'light' })
  await darkReaderLock.waitFor({ state: 'detached' })
  assert.equal(await webPage.locator('html').evaluate(node => getComputedStyle(node).colorScheme), 'light')
  await webPage.getByRole('button', { name: 'Service controls', exact: true }).click()
  const webSheet = webPage.getByRole('dialog', { name: 'Service controls' })
  const webProfile = webSheet.getByRole('region', { name: 'Profile', exact: true })
  const webAdd = webProfile.getByRole('button', { name: 'Add profile' })
  await webAdd.waitFor()
  await expectProfileLayout(webProfile)
  await webProfile.getByRole('combobox', { name: 'Profile' }).waitFor()
  assert.equal(await webProfile.locator('.service-profile-select').evaluate(control => Math.round(control.getBoundingClientRect().height)), 32)
  assert.deepEqual(await webProfile.locator('.profile-actions').getByRole('button').evaluateAll(buttons =>
    buttons.map(button => button.getAttribute('aria-label'))), ['Edit profile', 'Delete profile', 'Update profile'])
  await webAdd.click()
  const addWebProfile = webPage.getByRole('dialog', { name: 'Add profile' })
  await addWebProfile.getByRole('textbox', { name: 'Name', exact: true }).fill('Router backup')
  await addWebProfile.getByRole('textbox', { name: 'Subscription URL' }).fill('https://example.invalid/router.json')
  await addWebProfile.getByRole('button', { name: 'Save', exact: true }).click()
  await addWebProfile.waitFor({ state: 'hidden' })
  assert.equal(await webPage.title(), 'Sing Man')
  await webPage.getByRole('button', { name: 'Service controls', exact: true }).click()
  await webSheet.getByRole('button', { name: 'Settings', exact: true }).click()
  assert.match(await webPage.getByRole('tablist').ariaSnapshot(), /tab "Configuration"[\s\S]*tab "Application"[\s\S]*tab "Logs"/)
  const webSettings = webPage.getByRole('tabpanel', { name: 'Configuration' })
  await webSettings.getByRole('button', { name: 'Preview configuration' }).click()
  const webPreviewDialog = webPage.getByRole('dialog', { name: 'Home · Preview', exact: true })
  await webPreviewDialog.getByRole('button', { name: 'Open local file' }).waitFor()
  await webPreviewDialog.getByRole('button', { name: 'Close', exact: true }).click()
  await webPreviewDialog.waitFor({ state: 'hidden' })
  await webSettings.getByRole('button', { name: 'Edit profile', exact: true }).click()
  const webEditor = webPage.getByRole('dialog', { name: 'Home · Edit subscription' })
  await webEditor.getByRole('textbox', { name: 'Subscription URL' }).fill('https://example.invalid/updated.json')
  await webEditor.getByRole('button', { name: 'Save', exact: true }).click()
  await webEditor.waitFor({ state: 'hidden' })
  const webChooser = webSettings.getByRole('combobox', { name: 'Profile' })
  await webChooser.click()
  await webPage.getByRole('option', { name: 'Router backup' }).click()
  await webChooser.getByText('Router backup', { exact: true }).waitFor()
  await webPage.setViewportSize({ width: 260, height: 540 })
  const moreProfileActions = webSettings.getByRole('button', { name: 'More configuration actions' })
  await moreProfileActions.press('Enter')
  const deleteProfile = webPage.getByRole('menuitem', { name: 'Delete', exact: true })
  await deleteProfile.waitFor()
  await webSettings.getByRole('button', { name: 'Update profile' }).waitFor()
  await deleteProfile.press('Enter')
  const deleteWebDialog = webPage.getByRole('dialog', { name: 'Delete profile?' })
  await deleteWebDialog.getByText('Router backup', { exact: true }).waitFor()
  await deleteWebDialog.getByRole('button', { name: 'Cancel', exact: true }).click()
  await deleteWebDialog.waitFor({ state: 'hidden' })
  await moreProfileActions.and(webPage.locator(':focus')).waitFor()
  await webPage.setViewportSize({ width: 360, height: 540 })
  await moreProfileActions.waitFor({ state: 'hidden' })
  await webSettings.getByRole('button', { name: 'Delete profile' }).waitFor()
  await webPage.getByRole('tab', { name: 'Logs' }).click()
  await webPage.getByRole('heading', { name: 'App logs' }).waitFor()
  await webPage.getByRole('tab', { name: 'Application' }).click()
  await webPage.getByText('OpenWrt', { exact: true }).waitFor()
  await expectSettingsLayout(webPage.locator('.settings-page > .settings-card'), 3)
  assert.deepEqual(await webPage.locator('.settings-page h2').allTextContents(), commonSettings)
  const startup = webPage.getByRole('switch', { name: 'Run at startup' })
  const delay = webPage.getByRole('switch', { name: 'Startup delay' })
  await delay.waitFor()
  await startup.click()
  await delay.waitFor({ state: 'hidden' })
  await startup.click()
  await delay.waitFor()
  assert.equal(await webPage.getByText('UWP loopback', { exact: true }).count(), 0)
  await selectAppearance(webPage, webPage.locator('#root > .app-provider'))
  assert.equal(await webPage.evaluate(() => document.documentElement.scrollWidth), 360)
  await webPage.evaluate(() => {
    Object.defineProperty(navigator, 'languages', { configurable: true, value: ['de-DE', 'zh-Hans'] })
    window.dispatchEvent(new Event('languagechange'))
  })
  await webPage.getByRole('tab', { name: '应用设置' }).waitFor()
  console.log('PASS webui layout, language fallback and languagechange')
  const chineseWeb = await browser.newPage({ viewport: { width: 360, height: 540 }, locale: 'zh-TW', reducedMotion: 'reduce' })
  await chineseWeb.goto(browserUrl)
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
} finally {
  await browser?.close()
  await webServer?.close()
  await server.close()
  await new Promise(resolve => panelServer.close(resolve))
}
