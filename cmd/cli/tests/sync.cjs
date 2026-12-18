const assert = require('node:assert/strict')
const path = require('node:path')

module.exports = async function checkSync(browser, serveAsset, reportError) {
  const page = await browser.newPage({ viewport: { width: 1040, height: 370 }, locale: 'en-US', reducedMotion: 'reduce' })
  page.on('pageerror', reportError)
  page.setDefaultTimeout(5000)
  await page.addInitScript(() => {
    window.EventSource = class {
      constructor() { window.stream = this; setTimeout(() => this.onopen(), 0) }
      close() { this.closed = true }
    }
  })
  const snapshot = {
    revision: 1, status: 'stopped', appVersion: '0.1.0', coreVersion: '1.14.7', activeProfileId: 'a',
    profiles: ['a', 'b'].map(id => ({ id, source: 'local', name: 'Profile ' + id })),
    settings: {}, logs: [], dashboard: { state: 'disabled' }, canManageProfiles: true,
  }
  let states = 0, reads = 0
  const prefs = { language: 'en', themeMode: 'system', colorScheme: 'blue' }
  const patches = []
  await page.route('http://sync.test/**', async route => {
    const url = new URL(route.request().url()).pathname
    if (url.endsWith('/identity')) return route.fulfill({ json: { authenticated: true, platform: 'Debian', version: snapshot.appVersion } })
    if (url.endsWith('/snapshot')) { states++; return route.fulfill({ json: snapshot }) }
    if (url.endsWith('/commands')) {
      const result = { ...snapshot, activeProfileId: route.request().postDataJSON().id, revision: ++snapshot.revision }
      Object.assign(snapshot, result)
      await notify('state:' + result.revision)
      if (result.activeProfileId === 'b') {
        snapshot.activeProfileId = 'a'
        await notify('state:' + ++snapshot.revision)
      }
      await page.clock.fastForward(100)
      return route.fulfill({ json: result })
    }
    if (url.endsWith('/preferences')) {
      if (route.request().method() === 'PUT') {
        if (route.request().postDataJSON().themeMode === 'light') return route.fulfill({ status: 500 })
        patches.push(route.request().postDataJSON())
        Object.assign(prefs, patches.at(-1))
      } else reads++
      return route.fulfill({ json: prefs })
    }
    return serveAsset(route, path.resolve('cmd/cli/assets/dist', url === '/' ? 'index.html' : url.slice(1)))
  })
  const notify = data => page.evaluate(data => { for (let i = 0; i < 5; i++) window.stream.onmessage({ data }) }, data)
  const visibility = hidden => page.evaluate(value => {
    Object.defineProperty(document, 'hidden', { configurable: true, value })
    document.dispatchEvent(new Event('visibilitychange'))
  }, hidden)
  try {
    await page.clock.install()
    await page.goto('http://sync.test')
    await page.getByRole('button', { name: 'Settings', exact: true }).click()
    await page.getByRole('tab', { name: 'Configuration' }).click()
    const selected = page.locator('.profile-card [role=combobox]')
    await selected.getByText('Profile a').waitFor()
    snapshot.activeProfileId = 'b'
    await notify('state')
    await selected.getByText('Profile b').waitFor()
    assert.deepEqual([states, reads], [2, 1])
    await page.getByRole('tab', { name: 'App', exact: true }).click()
    prefs.colorScheme = 'pink'
    await notify('preferences')
    await page.getByRole('combobox', { name: 'Color scheme' }).getByText('Pink').waitFor()
    assert.deepEqual([states, reads], [2, 2])
    await page.getByRole('combobox', { name: 'Theme' }).click()
    await page.getByRole('option', { name: 'Dark' }).click()
    await page.waitForTimeout(100)
    assert.deepEqual(patches, [{ themeMode: 'dark' }])
    const area = page.locator('.service-settings-content')
    const thumb = page.locator('.ui-scroll-thumb.visible')
    const center = () => area.evaluate(el => {
      const r = el.querySelector('.settings-card').getBoundingClientRect()
      return Math.abs(r.left + r.width / 2 - innerWidth / 2)
    })
    assert.ok(await center() <= 1)
    await area.evaluate(el => el.scrollTop = 10)
    await thumb.waitFor()
    assert.equal(await thumb.evaluate(el => el.offsetWidth), 3)
    const box = await thumb.boundingBox()
    await page.mouse.move(box.x + 1, box.y + 4)
    await page.locator('.ui-scroll-thumb.wide').waitFor()
    await page.mouse.down()
    await page.mouse.move(box.x + 1, box.y + 64)
    await page.mouse.up()
    assert.ok(await area.evaluate(el => el.scrollTop > 10))
    assert.ok(await center() <= 1)
    await page.mouse.move(100, 100)
    await thumb.waitFor({ state: 'hidden' })
    await visibility(true)
    assert.ok(await page.evaluate(() => window.stream.closed))
    prefs.language = 'zh-Hans'
    const resumed = page.waitForResponse('**/snapshot')
    await visibility(false)
    await resumed
    await page.getByRole('tab', { name: '配置', exact: true }).waitFor()
    assert.deepEqual([states, reads], [3, 3])
    await page.clock.fastForward(120000)
    assert.deepEqual([states, reads], [3, 3])
    await page.clock.fastForward(60000)
    await page.waitForTimeout(100)
    assert.deepEqual([states, reads], [4, 4])
    await page.evaluate(() => window.stream.onopen())
    await page.waitForTimeout(100)
    assert.deepEqual([states, reads], [5, 5])
    await page.getByRole('tab', { name: '配置', exact: true }).click()
    const select = async name => {
      await selected.click()
      const done = page.waitForResponse('**/commands')
      await page.getByRole('option', { name, exact: true }).click()
      await done
    }
    await select('Profile a')
    await selected.getByText('Profile a').waitFor()
    await notify('state:2')
    await page.clock.fastForward(100)
    assert.equal(states, 5)
    const newer = page.waitForResponse('**/snapshot')
    await select('Profile b')
    await newer
    await selected.getByText('Profile a').waitFor()
    assert.equal(states, 6)
    const fallback = page.waitForResponse('**/snapshot')
    await notify('state:0')
    await fallback
    assert.equal(states, 7)
    prefs.language = 'en'
    await notify('preferences')
    await page.getByRole('tab', { name: 'App', exact: true }).click()
    const theme = page.getByRole('combobox', { name: 'Theme' })
    await theme.click()
    await page.getByRole('option', { name: 'Light' }).click()
    const failure = page.getByText('Could not save appearance settings')
    await failure.waitFor()
    prefs.colorScheme = 'blue'
    await notify('preferences')
    await page.getByRole('combobox', { name: 'Color scheme' }).getByText('Blue').waitFor()
    assert.equal(await theme.innerText(), 'Dark')
    assert.ok(await failure.isVisible())
    await theme.click()
    await page.getByRole('option', { name: 'System' }).click()
    await failure.waitFor({ state: 'hidden' })
    console.log('PASS save failure survives background refresh until retry')
    console.log('PASS command deduplication, concurrent revision and fallback')
    console.log('PASS merged notifications, preference patch, visibility recovery, overlay geometry, drag and auto-hide')
  } finally {
    await page.close()
  }
}
