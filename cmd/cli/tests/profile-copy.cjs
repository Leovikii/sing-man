const assert = require('node:assert/strict')
const path = require('node:path')

module.exports = async function checkProfileCopy(browser, serveAsset, reportError) {
  console.time('Profile matrix')
  for (const hasTouch of [false, true]) for (const desktop of [false, true]) {
    await Promise.all([false, true].map(zh => checkLocale(hasTouch, desktop, zh)))
  }

  console.timeEnd('Profile matrix')

  async function checkLocale(hasTouch, desktop, zh) {
    const label = (en, cn) => zh ? cn : en
    const context = await browser.newContext({ locale: label('en-US', 'zh-CN'), viewport: { width: 1040, height: 720 }, hasTouch, colorScheme: hasTouch ? 'dark' : 'light', reducedMotion: 'reduce' })
    const page = await context.newPage()
    page.on('pageerror', reportError)
    page.setDefaultTimeout(4000)
    const preferences = { language: label('en', 'zh-Hans'), themeMode: 'system', colorScheme: 'blue' }
    const longName = label('Travel·', '出差·').repeat(18)
    const snapshot = {
      directories: { data: '/etc/sing-man', work: '/var/lib/sing-box' },
      status: 'running', appVersion: '0.1.0-rc.2', coreVersion: '1.14.6', activeProfileId: 'a',
      profiles: [{ id: 'a', name: 'Home', source: 'nodes', updatedAt: new Date(Date.now() - 5 * 60_000).toISOString(), address: 'https://example.test/nodes' },
        { id: 'b', name: longName, source: 'local' },
        ...Array.from({ length: 30 }, (_, i) => ({ id: 'local-' + i, name: 'Local ' + i, source: 'local' })),
        { id: 'c', name: 'Office', source: 'subscription', updatedAt: '2020-01-02T12:00:00', address: 'https://example.test/full' }],
      configOverrides: true, logLevelOverride: 'warn', logs: [], settings: {accelerate:true}, dashboard: { state: 'disabled' }, canManageProfiles: true,
    }
    const file = { content: '{"log":{"level":"info"}}', revision: 'test' }
    let unreadable = false
    const read = preview => unreadable ? null : preview ? { content: JSON.stringify(JSON.parse(file.content), null, 2) } : file
    const calls = []
    const previews = []
    let blockedSave
    const previewDraft = input => {
      previews.push(input)
      if (input.address?.endsWith('/bad')) return { error: 'private-fixture-diagnostic' }
      return { content: JSON.stringify(input.content ? JSON.parse(input.content) : { source: input.source }, null, 2), digest: input.content ? undefined : 'remote-digest' }
    }
    let error = ''
    const execute = command => {
      calls.push(command)
      if (blockedSave && command.kind === 'saveProfile') return blockedSave.promise
      if (error) return { ...snapshot, notice: { intent: 'error', message: { text: error } } }
      if (command.kind === 'setAccelerate') snapshot.settings.accelerate = command.accelerate
      if (command.kind === 'selectProfile') snapshot.activeProfileId = command.id
      if (command.kind === 'saveProfile' && command.content) file.content = command.content
      return snapshot
    }
    if (desktop) await page.exposeFunction('host', (method, input, preview) => {
      switch (method) {
        case 'Preferences': return preferences
        case 'Version': return snapshot.appVersion
        case 'Snapshot': return snapshot
        case 'PreviewDraft': return previewDraft(input)
        case 'UWPApps': return [{sid:'1',name:'Mail',exempt:false}]
        case 'Configuration': return read(preview)
        case 'Execute': return execute(input)
        case 'SetWindowTheme': case 'SetPreferences': case 'AcknowledgeTrayNotice': return {}
        default: throw Error('Unexpected Windows call ' + method)
      }
    })
    await page.route('http://copy.test/**', async route => {
      const url = new URL(route.request().url()).pathname
      const reply = json => route.fulfill({ json })
      if (url === '/wails/runtime.js') return route.fulfill({ contentType: 'text/javascript', body:
        'export const Events={On:()=>()=>{}},Call={ByName:(name,...args)=>window.host(name.split(".").pop(),...args)}' })
      if (url.endsWith('/identity')) return reply({ authenticated: true, platform: 'Debian', version: snapshot.appVersion })
      if (url.endsWith('/preferences')) return reply(preferences)
      if (url.endsWith('/snapshot')) return reply(snapshot)
      if (url.endsWith('/configuration') && route.request().method() === 'POST') return reply(previewDraft(route.request().postDataJSON()))
      if (url.endsWith('/configuration')) return reply(read(new URL(route.request().url()).searchParams.has('preview')))
      if (url.endsWith('/commands')) return reply(await execute(route.request().postDataJSON()))
      return serveAsset(route, path.resolve(desktop ? 'cmd/gui/frontend/dist' : 'cmd/cli/assets/dist', url === '/' ? 'index.html' : url.slice(1)))
    })
    const button = (name, root = page) => root.getByRole('button', { name, exact: true })
    const enter = async target => {
      await target.waitFor()
      await page.waitForFunction(el => !el.disabled, await target.elementHandle())
      await target.focus()
      assert.ok(await target.evaluate(el => el === document.activeElement), 'Keyboard focus missed ' + target)
      await page.keyboard.press('Enter')
    }
    const see = text => page.getByText(text, { exact: true }).first().waitFor()
    const card = page.locator('.profile-card')
    const choose = async (name, container = card) => {
      await container.getByRole('combobox').click()
      await page.getByRole('option',{name,exact:true}).click()
    }
    const switchTab = async name => page.locator('.configuration-dialog').getByRole('tab',{name,exact:true}).click()
    const discard = label('Discard', '放弃')
    const cancel = label('Cancel', '取消')
    const close = label('Close', '关闭')
    const unsaved = label('Unsaved changes','未保存')
    const area = page.locator('.configuration-dialog .config-code:visible')
    const save = label('Save', '保存')
    const edit = label('Edit profile', '编辑配置')
    const update = button(label('Update profile', '更新配置'), card)
    const closed = () => page.locator('.configuration-dialog').waitFor({ state: 'detached' })
    try {
      await page.goto('http://copy.test')
      const settings = button(label('Settings', '设置'))
      await settings.waitFor()
      await page.setViewportSize({ width: 164, height: 350 })
      const more = button(label('More actions', '更多操作'))
      if (hasTouch) await more.tap()
      else await enter(more)
      for (const name of [label('Settings', '设置'), label('Control panel', '控制面板')]) {
        await page.getByRole('menuitem', { name, exact: true }).waitFor()
      }
      await page.keyboard.press('Escape')
      await page.waitForFunction(name => document.activeElement?.ariaLabel === name, label('More actions', '更多操作'))
      await page.setViewportSize({ width: 1040, height: 720 })
      await enter(button(label('Control panel', '控制面板')))
      const panel = page.getByRole('dialog')
      await button(label('Update profile', '更新配置'), panel).waitFor()
      assert.equal(await button(label('Use', '使用'), panel).count(), 0)
      const heading = panel.locator('.profile-heading')
      const recent = label('5m ago','5分钟前')
      const sourceIcon = root => root.locator('.profile-heading > span svg[aria-hidden=true] path').first().getAttribute('d')
      const nodesIcon = await sourceIcon(panel)
      assert.equal(await heading.locator('time').textContent(), recent)
      assert.equal(await heading.locator('span').textContent(), label('Remote nodes','远程节点'))
      assert.equal(await heading.locator('svg[aria-hidden=true]').count(), 3)
      await choose(longName, panel)
      await button(label('Update profile', '更新配置'), panel).waitFor({ state: 'hidden' })
      assert.equal(snapshot.activeProfileId, 'b')
      assert.equal(await heading.locator('time').count(), 0)
      assert.equal(await heading.locator('span').textContent(), label('Local configuration','本地配置'))
      const localIcon = await sourceIcon(panel)
      await choose('Office', panel)
      await heading.getByText('2020/01/02').waitFor()
      const remoteIcon = await sourceIcon(panel)
      assert.equal(new Set([localIcon, remoteIcon, nodesIcon]).size, 3)
      await choose('Home', panel)
      await button(label('Update profile', '更新配置'), panel).waitFor()
      assert.equal(snapshot.activeProfileId, 'a')
      await checkLayout(page, true)
      await button(label('Preview configuration', '预览配置'), panel).click()
      const quickPreview = area
      assert.equal(await quickPreview.inputValue(), read(true).content)
      if (hasTouch) await page.touchscreen.tap(5, 5)
      else await page.mouse.click(5, 5)
      await closed()
      await panel.waitFor({ state: 'hidden' })
      if (hasTouch) await settings.tap()
      else await enter(settings)
      await page.getByRole('tab', { name: label('Configuration', '配置'), exact: true }).waitFor()
      await page.getByRole('switch', { name: label('Config override', '配置覆盖'), exact: true }).waitFor()
      await enter(page.getByRole('combobox', { name: label('Log level', '日志级别') }))
      assert.deepEqual(await page.getByRole('option').allTextContents(), ['Default', 'trace', 'debug', 'info', 'warn', 'error', 'fatal', 'panic'])
      await page.keyboard.press('Escape')
      assert.equal(await button(label('Use','使用')).count(),0)
      await button(edit, card).focus()
      await page.locator('.configuration-selector').evaluate(el => { el.style.width = '90px' })
      await page.waitForFunction(name => document.activeElement?.ariaLabel === name, label('More profile actions', '更多配置操作'))
      await button(label('More profile actions', '更多配置操作'), card).click()
      await page.getByRole('menuitem', { name: edit, exact: true }).waitFor()
      const remove = page.getByRole('menuitem', { name: label('Delete profile', '删除配置'), exact: true })
      assert.equal(await remove.getAttribute('aria-disabled'), 'true')
      assert.ok(await remove.getAttribute('aria-description'))
      await remove.focus()
      assert.ok(await remove.evaluate(el => el === document.activeElement))
      await page.keyboard.press('Escape')
      await button(label('More profile actions', '更多配置操作'), card).focus()
      await page.locator('.configuration-selector').evaluate(el => { el.style.width = '' })
      await page.waitForFunction(() => document.activeElement === document.querySelector('.profile-card .profile-actions button'))
      await see(recent)
      assert.doesNotMatch(await card.innerText(), /KiB|GiB|Expires|到期|已用/)
      const time = card.locator('.profile-heading time')
      const full = await time.getAttribute('title')
      assert.ok(full.startsWith(label('Last updated','上次更新')))
      assert.equal(await time.getAttribute('aria-description'),full)
      assert.doesNotMatch(await card.innerText(), /Skipped|已跳过/)
      await checkLayout(page)
      const original = file.content
      file.content = JSON.stringify({ path: 'a'.repeat(600), values: Array.from({length: 120}, (_, i) => i) })
      await enter(button(label('Preview configuration', '预览配置'), card))
      assert.equal(await area.inputValue(), read(true).content)
      assert.ok(await area.evaluate(el => el.readOnly))
      assert.equal(await page.getByRole('dialog').count(),1)
      assert.ok(await area.evaluate(el => el.offsetHeight <= innerHeight / 2 + 1 && el.parentElement.scrollHeight <= el.parentElement.clientHeight + 1))
      await area.focus()
      const long = read(true).content
      file.content = original
      await area.press('PageDown')
      await page.waitForFunction(() => document.querySelector('.config-code')?.scrollTop > 0)
      const thumb = page.locator('.ui-scroll-thumb.visible')
      await thumb.waitFor()
      assert.ok(await area.evaluate(el => getComputedStyle(el).scrollbarWidth === 'none' &&
        el.scrollWidth <= el.clientWidth + 1 && el.scrollHeight > el.clientHeight))
      await page.keyboard.press('Control+a')
      assert.equal(await area.evaluate(el => el.value.slice(el.selectionStart, el.selectionEnd)), long)
      await checkLayout(page)
      await page.keyboard.press('Escape')
      await closed()
      const add = button(label('Add profile','新建配置'))
      await enter(add)
      await enter(button(cancel, panel))
      await closed()
      await enter(add)
      await page.mouse.click(5,5)
      await closed()
      await enter(add)
      const source = page.getByRole('combobox', { name: label('Source', '配置来源') })
      await page.locator('.configuration-form input[type=url]').fill('https://example.test/hidden')
      await source.click()
      await page.getByRole('option', { name: label('Remote nodes','远程节点'), exact: true }).click()
      assert.ok(await button(cancel, panel).isEnabled())
      assert.equal(await panel.getByText(unsaved, {exact:true}).count(), 0)
      await source.click()
      await page.getByRole('option', { name: label('Remote configuration','远程配置'), exact: true }).click()
      const restored = page.locator('.configuration-form input[type=url]')
      assert.equal(await restored.inputValue(), 'https://example.test/hidden')
      await restored.fill('')
      for (const name of [label('Remote nodes','远程节点'), label('Remote configuration','远程配置')]) {
        await source.click()
        await page.getByRole('option', { name, exact: true }).click()
        const fields = page.locator('.configuration-form input:not([type=file])')
        const nameInput = fields.first()
        const address = fields.last()
        assert.ok(await button(save).isDisabled())
        assert.equal(await button(close, panel).count(), 0)
        assert.ok(await button(cancel, panel).isEnabled())
        await nameInput.fill('Draft')
        await see(unsaved)
        if (name === label('Remote nodes','远程节点')) await checkLayout(page)
        assert.ok(await button(discard, panel).isEnabled())
        assert.ok(await button(save).isDisabled())
        await address.fill('   ')
        assert.ok(await button(save).isDisabled())
        await address.fill('https://example.test/a')
        assert.ok(await button(save).isEnabled())
        await switchTab(label('Preview','预览'))
        assert.equal(JSON.parse(await area.inputValue()).source,previews.at(-1).source)
        assert.equal(calls.filter(c=>c.kind==='saveProfile').length,0)
        await switchTab(label('Edit','编辑'))
        assert.equal(await address.inputValue(),'https://example.test/a')
        await nameInput.fill('   ')
        assert.ok(await button(save).isDisabled())
        await nameInput.fill('')
        await address.fill('')
        assert.equal(await panel.getByText(unsaved, {exact:true}).count(), 0)
        assert.ok(await button(cancel, panel).isEnabled())
      }
      const fields = page.locator('.configuration-form input:not([type=file])')
      await fields.first().fill('Remote')
      await fields.last().fill('https://example.test/bad')
      await switchTab(label('Preview','预览'))
      await page.locator('.configuration-dialog .fui-MessageBar').waitFor()
      assert.doesNotMatch(await panel.innerText(), /private-fixture/)
      await switchTab(label('Edit','编辑'))
      await fields.last().fill('https://example.test/remote')
      await switchTab(label('Preview','预览'))
      await area.waitFor()
      if (!desktop) {
        const warning = page.waitForEvent('dialog')
        const attempt = hasTouch ? page.close({ runBeforeUnload: true }) : page.evaluate(() => location.reload())
        const dialog = await warning
        assert.equal(dialog.type(), 'beforeunload')
        await dialog.dismiss()
        await attempt
        assert.ok(await area.isVisible())
      }
      await switchTab(label('Edit','编辑'))
      assert.equal(await fields.last().inputValue(), 'https://example.test/remote')
      await fields.first().fill('x'.repeat(129))
      await switchTab(label('Preview','预览'))
      await enter(button(save))
      await page.waitForFunction(el => el === document.activeElement, await fields.first().elementHandle())
      await fields.first().fill('Remote')
      blockedSave = Promise.withResolvers()
      await enter(button(save))
      await page.waitForFunction(el => el.disabled, await button(discard, panel).elementHandle())
      assert.equal(await button(close, panel).count(), 0)
      await page.keyboard.press('Escape')
      assert.ok(await button(discard, panel).isDisabled())
      blockedSave.resolve(snapshot)
      blockedSave = undefined
      await closed()
      assert.equal(calls.at(-1).previewDigest,'remote-digest')
      const invalid = label('Invalid configuration','配置无效')
      const details = card.locator('.profile-heading > span, .profile-heading time')
      for (const [name, type, timestamp] of [['Office',label('Remote configuration','远程配置'),'2020/01/02'], ['Home',label('Remote nodes','远程节点'),recent]]) {
        await choose(name)
        await see(timestamp)
        const before = await details.allTextContents()
        assert.deepEqual(before, [type, timestamp])
        assert.equal(await sourceIcon(card), name === 'Office' ? remoteIcon : nodesIcon)
        error = 'sing-box configuration check failed: fixture-diagnostic'
        await enter(update)
        await card.getByText(invalid).waitFor()
        assert.deepEqual(await details.allTextContents(), before)
        assert.doesNotMatch(await page.locator('body').innerText(), /fixture-diagnostic/)
        error = ''
        await enter(button(label('Retry configuration update','重试配置更新'),card))
        await card.getByText(invalid).waitFor({state:'hidden'})
      }
      error = 'sing-box configuration check failed'
      await choose(longName)
      await card.getByText(invalid).waitFor()
      assert.equal(snapshot.activeProfileId,'a')
      assert.equal(await update.count(),0)
      assert.ok(await button(label('Delete profile','删除配置'),card).isEnabled())
      await enter(button(edit,card))
      const editor = page.getByRole('textbox',{name:'JSON'})
      await editor.fill('{"log":{"level":"warn"}}')
      await switchTab(label('Preview','预览'))
      assert.equal(JSON.parse(await area.inputValue()).log.level,'warn')
      await page.mouse.click(5,5)
      await see(unsaved)
      assert.ok(await page.locator('.dialog-unsaved').evaluate(el => {
        const title = el.previousElementSibling.getBoundingClientRect()
        const status = el.getBoundingClientRect()
        const style = getComputedStyle(el)
        return status.left > title.right && status.top < title.bottom && style.fontWeight === '400' &&
          style.backgroundColor === 'rgba(0, 0, 0, 0)' && style.borderWidth === '0px' &&
          style.getPropertyValue('--colorStatusWarningForeground1').trim() !== ''
      }))
      assert.equal(await page.getByRole('dialog').count(),1)
      await switchTab(label('Edit','编辑'))
      assert.equal(await editor.inputValue(),'{"log":{"level":"warn"}}')
      await enter(button(save))
      await panel.locator('.fui-MessageBar').waitFor()
      assert.ok(await button(discard, panel).isEnabled())
      assert.equal(await editor.inputValue(),'{"log":{"level":"warn"}}')
      await button(discard, panel).click()
      await closed()
      assert.equal(file.content,'{"log":{"level":"info"}}')
      error = ''
      snapshot.activeProfileId = 'c'
      await page.evaluate(() => window.dispatchEvent(new Event('online')))
      await card.getByText('2020/01/02').waitFor()
      await choose('Home')
      await card.getByText(recent).waitFor()
      await choose(longName)
      await update.waitFor({state:'hidden'})
      assert.equal(snapshot.activeProfileId,'b')
      assert.equal(await sourceIcon(card), localIcon)
      unreadable = true
      const beforePreview = previews.length
      await enter(button(edit,card))
      await panel.locator('.fui-MessageBar').waitFor()
      await switchTab(label('Preview','预览'))
      assert.equal(await panel.locator('.fui-MessageBar').count(), 1)
      assert.equal(await panel.locator('.fui-Spinner').count(), 0)
      assert.equal(previews.length, beforePreview)
      await button(cancel, panel).click()
      await closed()
      unreadable = false
      await enter(button(edit,card))
      await editor.fill('{"log":{"level":"debug"}}')
      await page.keyboard.press('Escape')
      await see(unsaved)
      await checkLayout(page)
      assert.equal(await button(close, panel).count(), 0)
      await page.emulateMedia({ forcedColors: 'active' })
      const status = panel.getByRole('status').filter({ hasText: unsaved })
      await status.waitFor()
      assert.ok(await status.evaluate(el => getComputedStyle(el).color !== getComputedStyle(el.closest('[role=dialog]')).backgroundColor))
      await page.emulateMedia({ forcedColors: 'none' })
      await enter(button(discard, panel))
      await closed()
      await page.waitForFunction(el => document.activeElement === el, await button(edit,card).elementHandle())
      await enter(button(edit,card))
      await editor.fill('{"log":{"level":"debug"}}')
      await enter(button(save))
      await closed()
      assert.equal(file.content,'{"log":{"level":"debug"}}')
      assert.equal(await page.locator('.fui-Toast').count(),0)
      await choose('Home')
      await update.waitFor()
      await page.getByRole('tab', { name: label('App','应用'), exact: true }).click()
      assert.equal(await button(label('Clean working directory','清理工作目录')).getAttribute('aria-disabled'), 'true')
      await page.getByRole('tabpanel', { name: label('App','应用'), exact: true }).waitFor()
      const acceleration = page.getByRole('switch', { name: label('Download acceleration','下载加速'), exact: true })
      assert.equal(await acceleration.isChecked(), true)
      await acceleration.click()
      await page.waitForFunction(el => !el.checked && !el.disabled, await acceleration.elementHandle())
      assert.deepEqual(calls.at(-1), {kind:'setAccelerate', accelerate:false})
      assert.equal(await acceleration.isChecked(), false)
      for (const [name, path] of [[label('View Data folder','查看 数据目录'),snapshot.directories.data], [label('View Working directory','查看 工作目录'),snapshot.directories.work]]) {
        await enter(button(name))
        await see(path)
        assert.ok(await button(close, panel).isEnabled())
        assert.equal(await panel.locator('.directory-path').evaluate(el => getComputedStyle(el).userSelect), 'text')
        await page.keyboard.press('Escape')
        await panel.waitFor({ state: 'hidden' })
      }
      const sizes = await page.locator('.settings-action').evaluateAll(buttons => buttons.map(el=>el.offsetWidth))
      assert.ok(sizes.length>=2 && sizes.every(size=>size===sizes[0]),JSON.stringify(sizes))
      if (desktop) {
        await button(label('Edit','编辑')).click()
        await page.getByRole('checkbox',{name:'Mail'}).check({force:true})
        await page.mouse.click(5,5)
        await see(unsaved)
        await checkLayout(page)
        assert.equal(await button(close, panel).count(), 0)
        await page.getByRole('checkbox',{name:'Mail'}).uncheck()
        assert.equal(await panel.getByText(unsaved, {exact:true}).count(),0)
        await button(cancel, panel).click()
        await panel.waitFor({state:'hidden'})
      }
      assert.equal(await button(label('Clean data folder', '清理数据目录')).count(), 0)
      snapshot.status = 'stopped'
      const tab = name => page.getByRole('tab',{name,exact:true}).click()
      await tab(label('Configuration','配置'))
      await enter(update)
      await tab(label('App','应用'))
      await enter(button(label('Clean working directory','清理工作目录')))
      await see(snapshot.directories.work)
      await button(label('Cancel','取消')).click()
      await panel.waitFor({ state:'hidden' })
      assert.equal(calls.some(c=>c.kind==='cleanDirectory'),false)
      await enter(button(label('Clean working directory','清理工作目录')))
      error = 'fixture-clean-error'
      await enter(button(label('Clean','清理')))
      await panel.getByRole('alert').waitFor()
      error = ''
      await enter(button(label('Clean','清理')))
      await panel.waitFor({ state: 'hidden' })
      assert.deepEqual(calls.at(-1), { kind:'cleanDirectory', target:'work' })
      console.log('PASS profile copy and keyboard', desktop ? 'Windows' : 'WebUI', preferences.language, hasTouch ? 'touch' : 'mouse')
    } catch (err) {
      if (!page.isClosed()) console.error((await page.locator('body').ariaSnapshot()).slice(-1600))
      throw err
    } finally { await context.close() }
  }
}

async function checkLayout(page, quickPanel = false) {
  const style = await page.addStyleTag({ content: '* { transition: none !important }' })
  for (const [width, height] of [[1040, 720], [641, 480], [640, 480], [400, 480], [320, 350]]) {
    await page.setViewportSize({ width, height })
    for (const scale of [100, 150]) {
      const problems = await page.evaluate(async ([scale, quickPanel]) => {
        document.documentElement.style.fontSize = scale + '%'
        await new Promise(requestAnimationFrame)
        const problems = []
        const hit = matchMedia('(pointer: coarse)').matches ? 44 : 32
        const buttons = el => [...el.querySelectorAll(':scope > button')].filter(b => b.clientWidth)
        for (const el of document.querySelectorAll('.configuration-selector,.profile-card,.profile-actions,.product-dialog-title,.product-dialog-footer,.product-dialog-content,.config-caption,.settings-card,.configuration-dialog')) {
          if (el.scrollWidth > el.clientWidth + 1) problems.push([el.classList[0], 'overflow', el.scrollWidth, el.clientWidth])
          const group = buttons(el)
          const text = group.filter(b => !b.classList.contains('ui-icon-button'))
          for (const b of group) {
            if (b.offsetHeight < hit || b.offsetWidth < hit || b.scrollWidth > b.clientWidth + 1) problems.push(['target', b.innerText, b.offsetWidth, b.offsetHeight])
            if (!text.length) continue
            if (b.offsetHeight !== text[0].offsetHeight || (text.includes(b) && Math.abs(b.offsetWidth - text[0].offsetWidth) > 1)) {
              problems.push(['group', el.classList[0], b.ariaLabel, b.innerText, b.offsetWidth, b.offsetHeight])
            }
          }
        }
        const size = Math.max(hit, 32 * scale / 100)
        for (const b of document.querySelectorAll('.ui-icon-button')) {
          const expected = b.closest('.profile-actions') ? size : hit
          if (b.offsetWidth && (b.offsetWidth !== expected || b.offsetHeight !== expected || !b.ariaLabel)) problems.push(['icon', b.ariaLabel, b.offsetWidth, b.offsetHeight])
        }
        // An empty inline block exposes the text baseline, independent of glyph bounds.
        const baseline = el => {
          const text = el.lastChild
          const line = document.createElement('span')
          const mark = document.createElement('i')
          mark.style.display = 'inline-block'
          text.replaceWith(line)
          line.append(mark, text)
          const y = mark.getBoundingClientRect().top
          line.replaceWith(text)
          return y
        }
        for (const status of document.querySelectorAll('.dialog-unsaved:not(:empty)')) {
          const title = status.previousElementSibling
          if (status.getBoundingClientRect().top < title.getBoundingClientRect().bottom &&
              Math.abs(baseline(status) - baseline(title)) > 1) problems.push(['dialog baseline', title.textContent])
        }
        for (const heading of document.querySelectorAll('.profile-heading')) {
          const box = heading.getBoundingClientRect()
          const items = [...heading.children].map(el => el.getBoundingClientRect())
          const textRows = [...heading.children].map(el => {
            const icon = el.querySelector('svg').getBoundingClientRect()
            const range = document.createRange()
            range.selectNodeContents(el.lastChild)
            const text = range.getBoundingClientRect()
            const row = el.getBoundingClientRect()
            const gap = el.tagName === 'H3' ? 8 : 4
            if (icon.width !== 16 || icon.height !== 16 || Math.abs(icon.top + 8 - row.top - row.height / 2) > 1 ||
                Math.abs(text.left - icon.right - gap) > 1)
              problems.push(['icon alignment',el.tagName,icon.width,icon.height,text.left - icon.right])
            return baseline(el)
          })
          const visible = items.filter(r => r.top < box.bottom)
          if (textRows.slice(0, visible.length).some(y => Math.abs(y - textRows[0]) > 1))
            problems.push(['profile baseline', textRows])
          if (!visible.length || visible.some(r => r.right > box.right + 1 || r.bottom > box.bottom + 1))
            problems.push(['clipped profile info', box.width, visible.map(r => r.width)])
          if (items.length === 3 && innerWidth === 1040 && scale === 100 && !matchMedia('(pointer: coarse)').matches && visible.length < 3)
            problems.push(['missing profile info',box.width,items.map(r => r.width)])
        }
        const quick = [...document.querySelectorAll('.service-card .profile-action-button,.service-card .profile-actions')].map(b => b.getBoundingClientRect())
        if (quickPanel && (quick.length !== 2 || quick.some(b => b.width !== size * 3 + 8 || b.height !== size) || Math.abs(quick[0].right - quick[1].right) > 1)) {
          problems.push(['quick', quick.map(b => [b.width, b.height, b.right])])
        }
        return problems
      }, [scale, quickPanel])
      assert.deepEqual(problems, [], width + 'px ' + scale + '% ' + JSON.stringify(problems))
    }
  }
  await page.evaluate(() => { document.documentElement.style.fontSize = '' })
  await style.evaluate(el => el.remove())
  await page.setViewportSize({ width: 1040, height: 720 })
}
