const assert = require('node:assert/strict')
const fs = require('node:fs/promises')
const http = require('node:http')
const path = require('node:path')
const { chromium } = require(path.resolve(process.argv[2]))

async function main() {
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
    browser = await chromium.launch({ channel: 'msedge', headless: true })
    const page = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: 'en-US' })
    await page.goto(`http://127.0.0.1:${server.address().port}/`)
    const panel = page.getByRole('button', { name: 'Control panel', exact: true })
    await panel.click()
    const dialog = page.getByRole('dialog', { name: 'Control panel' })
    await dialog.waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Settings', exact: true }).count(), 0)
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
    await page.getByRole('button', { name: 'Settings', exact: true }).click()
    await page.getByRole('tab', { name: 'Configuration', exact: true }).waitFor()
    await page.setViewportSize({ width: 320, height: 350 })
    await panel.waitFor()
    await page.getByRole('button', { name: 'Settings', exact: true }).waitFor()
    await page.setViewportSize({ width: 164, height: 350 })
    const more = page.getByRole('button', { name: 'More actions', exact: true })
    await more.click()
    assert.equal(await page.getByRole('menuitem', { name: 'Settings', exact: true }).isVisible(), true)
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

    for (const labels of [
      { locale: 'en-US', settings: 'Settings', override: 'Config override', ports: 'Proxy all ports' },
      { locale: 'zh-CN', settings: '设置', override: '配置覆盖', ports: '代理所有端口' },
    ]) {
      const settingsPage = await browser.newPage({ viewport: { width: 1040, height: 720 }, locale: labels.locale })
      await settingsPage.goto(`http://127.0.0.1:${server.address().port}/`)
      await settingsPage.getByRole('button', { name: labels.settings, exact: true }).click()
      const toggle = settingsPage.getByRole('switch', { name: labels.override, exact: true })
      await toggle.waitFor()
      await toggle.press('Space')
      await settingsPage.getByRole('switch', { name: labels.ports, exact: true }).waitFor({ state: 'hidden' })
      assert.equal(await toggle.evaluate(element => element === document.activeElement), true)
      for (const [width, height] of [[1040, 720], [640, 480], [400, 480], [320, 350]]) {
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
              cardContainsOnlyHeading: heading === heading.parentElement.lastElementChild,
            }
          })
          assert.equal(layout.titleLines, 1, `${labels.locale} at ${width}px, ${size}%`)
          assert.ok(layout.switchWidth >= 48 && layout.trackWidth === 40)
          assert.ok(Math.abs(layout.rightGap) < 1)
          assert.equal(layout.cardContainsOnlyHeading, true)
        }
      }
      await toggle.press('Space')
      await settingsPage.getByRole('switch', { name: labels.ports, exact: true }).waitFor()
      await settingsPage.close()
    }
    console.log('PASS configuration override layout, 320–1040 px, English and Chinese, text scaling and keyboard focus')
  } finally {
    await browser?.close()
    server.close()
  }
}

main().catch(error => { console.error(error); process.exitCode = 1 })
