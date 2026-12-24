const assert = require('node:assert/strict')
const { spawn, execFileSync } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const delay = require('node:timers/promises').setTimeout
const { chromium } = require('playwright-core')
const port = 19783
const url = 'http://127.0.0.1:' + port
const root = fs.mkdtempSync(path.join(require('node:os').tmpdir(), 'sing-man-test-'))
const exe = path.join(root, 'webview.exe')
const dir = path.join(root, 'Sing Man')
const settings = path.join(dir, 'settings.json')
const env = { ...process.env, LOCALAPPDATA: root }
const live = () => fetch(url + '/json/version').then(r => r.ok).catch(() => false)
const config = () => JSON.parse(fs.readFileSync(settings))
const prefs = () => config().appearance

async function until(test) {
  for (let i = 0; i < 100; i++) {
    if (await test()) return
    await delay(100)
  }
  throw Error('Timed out waiting for ' + test)
}

async function run(check, reopen = false) {
  const child = spawn(exe, [], { env })
  let browser
  try {
    await until(live)
    browser = await chromium.connectOverCDP(url)
    const context = browser.contexts()[0]
    const page = context.pages()[0] ?? await context.waitForEvent('page', { timeout: 10000 })
    page.setDefaultTimeout(6000)
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.getByRole('button', { name: /^(Settings|设置)$/ }).click()
    await page.getByRole('tab').nth(1).click()
    // CDP can keep document.hidden false while the native window is hidden.
    const visible = () => execFileSync('pwsh.exe', ['-NoProfile', '-NonInteractive', '-Command',
      '(Get-Process -Id ' + child.pid + ').MainWindowHandle -ne 0'], { encoding: 'utf8', windowsHide: true }).trim() === 'True'
    await check(page, visible)
    if (reopen) {
      const theme = page.getByRole('combobox', { name: 'Theme' })
      await theme.click()
      await page.getByRole('listbox').waitFor()
      await page.keyboard.press('Escape')
      await page.getByRole('listbox').waitFor({ state: 'hidden' })
      assert(visible())
      await page.keyboard.press('Escape')
      assert(visible())
      await page.locator('.window-caption-close').click()
      await until(() => !visible())
      assert.equal(child.exitCode, null)
      const show = spawn(exe, [], { env })
      await until(() => show.exitCode !== null && visible())
      assert.equal(show.exitCode, 0)
      assert.equal(await theme.innerText(), 'Dark')
    }
    assert.deepEqual(errors, [])
    const quit = spawn(exe, ['--request-quit'], { env })
    await until(() => child.exitCode !== null && quit.exitCode !== null)
    assert.equal(child.exitCode, 0)
    assert.equal(quit.exitCode, 0)
  } finally {
    await browser?.close()
    if (child.exitCode === null) child.kill()
  }
  await until(async () => !(await live()))
}

async function main() {
  const probe = require('node:net').createServer()
  await new Promise((resolve, reject) => {
    probe.once('error', reject)
    probe.listen(port, '127.0.0.1', () => probe.close(resolve))
  })
  const version = fs.readFileSync('VERSION', 'utf8').trim()
  execFileSync('go', ['build', '-tags', 'production', '-trimpath', '-ldflags',
    '-s -w -H windowsgui -X main.version=' + version + ' -X main.browserTestArg=--remote-debugging-port=' + port,
    '-o', exe, './cmd/gui'], { stdio: 'inherit' })
  execFileSync('pwsh.exe', ['-NoProfile', '-File', 'cmd/gui/set-icon.ps1', exe, version, 'Sing Man'], { windowsHide: true })
  fs.mkdirSync(dir)
  const link = path.join(dir, 'update-12345')
  const target = path.join(root, 'outside')
  fs.mkdirSync(target)
  fs.writeFileSync(path.join(target, 'sentinel'), 'keep')
  fs.mkdirSync(path.join(dir, 'update-67890'))
  fs.symlinkSync(target, link, 'junction')
  fs.writeFileSync(settings, JSON.stringify({ appearance: { language: 'en', themeMode: 'system', colorScheme: 'blue' }, windows: { autoConnectMode: 'off' } }))
  await run(async page => {
    assert.equal(await page.locator('.sing-man-title').evaluate(el => getComputedStyle(el).getPropertyValue('--wails-draggable').trim()), 'drag')
    async function choose(index, label, key, value, section = 'appearance') {
      await page.getByRole('combobox').nth(index).click()
      await page.getByRole('option', { name: label, exact: true }).click()
      await page.getByRole('listbox').waitFor({ state: 'hidden' })
      await until(() => page.evaluate(async ({ section, key, value }) => {
        const { Call } = await import('/wails/runtime.js')
        if (section === 'appearance') return (await Call.ByName('main.Backend.Preferences'))[key] === value
        const { settings } = await Call.ByName('main.Backend.Snapshot')
        return settings[key === 'autoConnectMode' ? 'autoConnect' : key] === value
      }, { section, key, value }))
      assert.equal(config()[section][key], value)
      await until(async () => await page.getByRole('combobox').nth(index).innerText() === label)
      await page.locator('#root .app-provider').waitFor()
    }
    const accelerate = page.getByRole('switch', { name: 'Download acceleration' })
    assert.equal(await accelerate.isChecked(), true)
    // The startup update check can keep this switch disabled for eight seconds.
    await accelerate.click({ timeout: 12000 })
    await until(async () => await accelerate.isEnabled() && !await accelerate.isChecked())
    assert.equal(config().updates.accelerate, false)
    for (const [index, label, key, value] of [[0, 'Smart', 'autoConnectMode', 'smart'], [0, 'Off', 'autoConnectMode', 'off'], [1, 'Ask', 'closeAction', 'ask'], [1, 'Minimize to tray', 'closeAction', 'tray']]) {
      await choose(index, label, key, value, 'windows')
    }
    for (const mode of ['Light', 'Dark', 'System', 'Dark']) await choose(2, mode, 'themeMode', mode.toLowerCase())
    for (const color of ['Pink', 'Purple', 'Blue', 'Pink']) await choose(3, color, 'colorScheme', color === 'Purple' ? 'mauve' : color.toLowerCase())
    await choose(4, '简体中文', 'language', 'zh-Hans')
    await choose(4, 'English', 'language', 'en')
  }, true)
  await run(async page => {
    await page.getByRole('combobox', { name: 'Theme' }).waitFor()
    assert.equal(await page.getByRole('switch', { name: 'Download acceleration' }).isChecked(), false)
    assert.deepEqual(prefs(), { themeMode: 'dark', colorScheme: 'pink', language: 'en' })
    const theme = () => page.locator('#root .app-provider').getAttribute('data-theme')
    assert.equal(await theme(), 'dark')
    fs.renameSync(settings, settings + '.backup')
    fs.mkdirSync(settings)
    try {
      await page.getByRole('combobox', { name: 'Theme' }).click()
      await page.getByRole('option', { name: 'Light' }).click()
      await page.getByText('Could not save appearance settings').waitFor()
      assert.equal(await theme(), 'dark')
    } finally {
      fs.rmdirSync(settings)
      fs.renameSync(settings + '.backup', settings)
    }
  })
  const id = '17517eb3-77c4-487c-9c19-1404f4ca5a4b'
  const profiles = path.join(dir, 'profiles')
  fs.mkdirSync(profiles, { recursive: true })
  fs.writeFileSync(path.join(profiles, 'index.json'), JSON.stringify({ activeProfileId: id, profiles: [{ id, name: 'Broken', source: 'invalid' }] }))
  fs.writeFileSync(path.join(profiles, id + '.json'), '{}')
  fs.writeFileSync(settings, JSON.stringify({ appearance: { language: 'xx', themeMode: 'dark', colorScheme: 'bad' }, windows: { autoConnectMode: 'off' } }))
  await run(async (page, visible) => {
    await page.getByRole('tab').first().click()
    await page.getByRole('button', { name: /Edit profile|编辑配置/ }).first().click()
    await page.getByRole('dialog').waitFor()
    const draft = page.getByRole('textbox').first()
    await draft.fill('Keep this draft')
    await page.locator('[data-pending-draft]').first().waitFor({ state: 'attached' })
    await page.keyboard.press('Escape')
    assert.equal(await draft.inputValue(), 'Keep this draft')
    assert(visible())
    const blocked = spawn(exe, ['--request-quit'], { env })
    try {
      await delay(3500)
      assert.equal(blocked.exitCode, null)
      assert.equal(await draft.inputValue(), 'Keep this draft')
    } finally {
      blocked.kill()
    }
    await page.getByRole('button', { name: /^(Discard|放弃|放弃更改)$/ }).click()
    await page.getByRole('dialog').waitFor({ state: 'hidden' })
    await page.evaluate(() => {
      const create = document.createElement.bind(document)
      document.createElement = (name, options) => {
        if (name === 'form') throw Error('Injected render failure')
        return create(name, options)
      }
    })
    await page.getByRole('button', { name: /Edit profile|编辑配置/ }).first().click()
    await page.getByRole('button', { name: /^(Reload|重新加载)$/ }).click()
    await page.getByRole('button', { name: /^(Settings|设置)$/ }).waitFor()
  })
  const index = path.join(profiles, 'index.json')
  const original = { id, name: 'Original', source: 'local' }
  const added = { ...original, id: '17517eb3-77c4-487c-9c19-1404f4ca5a4c', name: 'Added' }
  fs.writeFileSync(index, JSON.stringify({ activeProfileId: id, profiles: [original] }))
  await run(async page => {
    await page.getByRole('tab').first().click()
    const button = name => page.getByRole('button', { name, exact: true }).first()
    await button(/^(Preview configuration|预览配置)$/).click()
    const dialog = page.getByRole('dialog')
    const preview = dialog.locator('textarea:visible')
    assert.deepEqual(JSON.parse(await preview.inputValue()), {})
    await dialog.getByRole('tab').first().click()
    await dialog.getByRole('textbox').first().fill('Changed')
    await button(/^(Save|保存)$/).click()
    await dialog.waitFor({ state: 'hidden' })
    assert.equal(JSON.parse(fs.readFileSync(index)).profiles[0].name, 'Changed')
    assert.equal(fs.readFileSync(path.join(profiles, id + '.json'), 'utf8'), '{}')
    await button(/^(Delete profile|删除配置)$/).click()
    await button(/^(Delete|删除)$/).click()
    await dialog.waitFor({ state: 'hidden' })
    assert.equal(fs.existsSync(path.join(profiles, id + '.json')), false)
  })
  fs.writeFileSync(index, JSON.stringify({ activeProfileId: id, profiles: [original] }))
  fs.writeFileSync(path.join(profiles, id + '.json'), '{}')
  await run(async page => {
    fs.writeFileSync(path.join(profiles, added.id + '.json'), '{}')
    for (const items of [[original, added], [{ ...original, name: 'Renamed' }], []]) {
      const external = JSON.stringify({ activeProfileId: items.length ? id : '', profiles: items })
      fs.writeFileSync(index, external)
      const result = await page.evaluate(async id => {
        const { Call } = await import('/wails/runtime.js')
        return Call.ByName('main.Backend.Execute', { kind: 'removeProfile', id })
      }, id)
      assert.match(result.notice.message.text, /index changed/)
      assert.equal(fs.readFileSync(index, 'utf8'), external)
      assert.equal(fs.readFileSync(path.join(profiles, id + '.json'), 'utf8'), '{}')
    }
  })
  assert.equal(fs.realpathSync(link), target)
  assert.equal(fs.readFileSync(path.join(target, 'sentinel'), 'utf8'), 'keep')
  assert.equal(fs.existsSync(path.join(dir, 'update-67890')), false)
  console.log('PASS WebView2 appearance, tray restore, restart, recovery, index conflicts and native quit')
}

main().catch(error => { console.error(error); process.exitCode = 1 })
  .finally(() => fs.rmSync(root, { recursive: true, force: true, maxRetries: 10 }))
