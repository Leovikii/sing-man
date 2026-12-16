const assert = require('node:assert/strict')
const path = require('node:path')

module.exports = async function checkProfileCopy(browser, serveAsset) {
  for (const hasTouch of [false, true]) for (const desktop of [false, true]) for (const zh of [false, true]) {
    const label = (en, cn) => zh ? cn : en
    const page = await browser.newPage({ locale: label('en-US', 'zh-CN'), viewport: { width: 1040, height: 720 }, hasTouch, colorScheme: hasTouch ? 'dark' : 'light', reducedMotion: 'reduce' })
    page.setDefaultTimeout(4000)
    const preferences = { language: label('en', 'zh-Hans'), themeMode: 'system', colorScheme: 'blue' }
    const longName = label('Travel·', '出差·').repeat(18)
    const snapshot = {
      directories: { data: '/etc/sing-man', work: '/var/lib/sing-box' },
      status: 'running', appVersion: '0.1.0-rc.2', coreVersion: '1.14.6', activeProfileId: 'a',
      profiles: [{ id: 'a', name: 'Home', source: 'nodes', address: 'https://example.test/nodes', nodeCount: 2, skippedCount: 8, used: 1024, total: 1073741824, expire: 1800000000 },
        { id: 'b', name: longName, source: 'local' }],
      configOverrides: true, logLevelOverride: 'warn', logs: [], settings: {}, dashboard: { state: 'disabled' }, canManageProfiles: true,
    }
    const file = { content: '{"log":{"level":"info"}}', revision: 'test' }
    const read = preview => preview ? { content: JSON.stringify(JSON.parse(file.content), null, 2) } : file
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
      if (!desktop && command.kind === 'cleanDirectory' && command.target === 'data') return {reset:true}
      if (error) return { ...snapshot, notice: { intent: 'error', message: { text: error } } }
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
        case 'OpenDirectory': calls.push(input); return null
        case 'Execute': return execute(input)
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
      await choose(longName, panel)
      await button(label('Update profile', '更新配置'), panel).waitFor({ state: 'hidden' })
      assert.equal(snapshot.activeProfileId, 'b')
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
      await page.locator('.configuration-selector').evaluate(el => { el.style.width = '90px' })
      await button(label('More profile actions', '更多配置操作'), card).click()
      await page.getByRole('menuitem', { name: edit, exact: true }).waitFor()
      await page.keyboard.press('Escape')
      await page.locator('.configuration-selector').evaluate(el => { el.style.width = '' })
      await see(label('Used 1 KiB','已用 1 KiB'))
      assert.doesNotMatch(await card.innerText(), /Skipped|已跳过/)
      await checkLayout(page)
      await enter(button(label('Preview configuration', '预览配置'), card))
      assert.equal(await area.inputValue(), read(true).content)
      assert.ok(await area.evaluate(el => el.readOnly))
      assert.equal(await page.getByRole('dialog').count(),1)
      assert.ok(await area.evaluate(el => el.offsetHeight <= innerHeight / 2 + 1 && el.parentElement.scrollHeight <= el.parentElement.clientHeight + 1))
      await area.focus()
      await page.keyboard.press('Control+a')
      assert.ok(await area.evaluate(el => !el.selectionStart && el.selectionEnd === el.value.length))
      await checkLayout(page)
      await page.keyboard.press('Escape')
      await closed()
      await enter(button(label('Add profile','新建配置')))
      const source = page.getByRole('combobox', { name: label('Source', '配置来源') })
      for (const name of [label('Remote nodes','远程节点'), label('Remote configuration','远程配置')]) {
        await source.click()
        await page.getByRole('option', { name, exact: true }).click()
        const fields = page.locator('.configuration-form input:not([type=file])')
        const nameInput = fields.first()
        const address = fields.last()
        assert.ok(await button(save).isDisabled())
        await nameInput.fill('Draft')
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
      await switchTab(label('Edit','编辑'))
      await fields.first().fill('x'.repeat(129))
      await switchTab(label('Preview','预览'))
      await enter(button(save))
      await page.waitForFunction(el => el === document.activeElement, await fields.first().elementHandle())
      await fields.first().fill('Remote')
      blockedSave = Promise.withResolvers()
      await enter(button(save))
      await page.waitForFunction(() => document.querySelectorAll('.configuration-dialog button:disabled').length >= 3)
      assert.ok(await button(label('Cancel','取消'), panel).isDisabled())
      assert.ok(await button(label('Close','关闭'), panel).isDisabled())
      blockedSave.resolve(snapshot)
      blockedSave = undefined
      await closed()
      assert.equal(calls.at(-1).previewDigest,'remote-digest')
      error = 'sing-box configuration check failed: fixture-diagnostic'
      const invalid = label('Invalid configuration','配置无效')
      await enter(update)
      await card.getByText(invalid).waitFor()
      assert.doesNotMatch(await page.locator('body').innerText(), /fixture-diagnostic/)
      error = ''
      await enter(button(label('Retry configuration update','重试配置更新'),card))
      await card.getByText(invalid).waitFor({state:'hidden'})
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
        const badge = el.getBoundingClientRect()
        return badge.left > title.right && badge.top < title.bottom
      }))
      assert.equal(await page.getByRole('dialog').count(),1)
      await switchTab(label('Edit','编辑'))
      assert.equal(await editor.inputValue(),'{"log":{"level":"warn"}}')
      await button(label('Cancel','取消')).click()
      await closed()
      assert.equal(file.content,'{"log":{"level":"info"}}')
      error = ''
      await choose('Home')
      await update.waitFor()
      await choose(longName)
      await update.waitFor({state:'hidden'})
      assert.equal(snapshot.activeProfileId,'b')
      await enter(button(edit,card))
      await editor.fill('{"log":{"level":"debug"}}')
      await page.keyboard.press('Escape')
      await see(unsaved)
      await checkLayout(page)
      await button(label('Close','关闭'),page.getByRole('dialog')).click()
      await closed()
      await enter(button(edit,card))
      await editor.fill('{"log":{"level":"debug"}}')
      await enter(button(save))
      await closed()
      assert.equal(file.content,'{"log":{"level":"debug"}}')
      assert.equal(await page.locator('.fui-Toast').count(),0)
      await choose('Home')
      await update.waitFor()
      await page.getByRole('tab', { name: label('Application','应用设置'), exact: true }).click()
      assert.equal(await button(label('Clean working directory','清理工作目录')).getAttribute('aria-disabled'), 'true')
      await enter(button(label('Open Data folder','打开 数据目录')))
      if (!desktop) {
        await see(snapshot.directories.data)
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
        await button(label('Cancel','取消')).click()
        await panel.waitFor({state:'hidden'})
      }
      const clean = button(label('Clean data folder', '清理数据目录'))
      assert.equal(await clean.getAttribute('aria-disabled'), 'true')
      if (desktop) assert.equal(calls.at(-1), 'data')
      snapshot.status = 'stopped'
      const tab = name => page.getByRole('tab',{name,exact:true}).click()
      await tab(label('Configuration','配置'))
      await enter(update)
      await tab(label('Application','应用设置'))
      await enter(button(label('Clean working directory','清理工作目录')))
      await see(snapshot.directories.work)
      error = 'fixture-clean-error'
      await enter(button(label('Clean','清理')))
      await panel.getByRole('alert').waitFor()
      error = ''
      await enter(button(label('Clean','清理')))
      await panel.waitFor({ state: 'hidden' })
      assert.deepEqual(calls.at(-1), { kind:'cleanDirectory', target:'work' })
      await enter(clean)
      assert.match(await panel.innerText(), desktop ? /exit Sing Man|退出 Sing Man/ : /WebUI/)
      await enter(button(label('Cancel','取消')))
      await panel.waitFor({ state: 'hidden' })
      assert.equal(calls.filter(c => c.kind === 'cleanDirectory' && c.target === 'data').length, 0)
      await enter(clean)
      await enter(button(label('Clean','清理')))
      await panel.waitFor({ state: 'hidden' })
      assert.deepEqual(calls.at(-1), { kind: 'cleanDirectory', target: 'data' })
      if (!desktop) {
        await see(label('WebUI stopped', 'WebUI 已停止'))
        let requests = 0
        page.on('request', req => { if (req.url().endsWith('/identity')) requests++ })
        await page.evaluate(() => window.dispatchEvent(new Event('sing-man-sign-out')))
        await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
        assert.equal(requests, 0)
      }
      console.log('PASS profile copy and keyboard', desktop ? 'Windows' : 'WebUI', preferences.language, hasTouch ? 'touch' : 'mouse')
    } catch (err) {
      console.error((await page.locator('body').ariaSnapshot()).slice(-1600))
      throw err
    } finally { await page.close() }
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
        for (const el of document.querySelectorAll('.configuration-selector,.profile-card,.profile-actions,.product-dialog-footer,.product-dialog-content,.config-caption,.settings-card,.configuration-dialog')) {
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
