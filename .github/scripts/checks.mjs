import { execFileSync } from 'node:child_process'
import { appendFileSync } from 'node:fs'

const [mode, base = 'HEAD'] = process.argv.slice(2)
if (base.startsWith('-')) throw Error('Expected a Git revision')
const git = (...args) => execFileSync('git', args, { encoding: 'utf8' }).split('\0').filter(Boolean)
const ci = mode === 'scope'
const files = mode === 'full' ? [] : git('diff', '--no-renames', '--name-only', '-z', base, ...(ci ? ['HEAD'] : []), '--')
if (mode === 'quick') files.push(...git('ls-files', '--others', '--exclude-standard', '-z'))
const changed = (...paths) => files.some(file => paths.some(path => file === path || file.startsWith(path + '/')))
const shared = mode === 'full' || changed('.github', '.gitattributes', 'VERSION', 'LICENSE', 'package.json', 'pnpm-lock.yaml', 'pnpm-workspace.yaml', 'ui')
const frontend = shared || changed('cmd/gui/frontend', 'cmd/cli/frontend', 'cmd/cli/tests', 'cmd/gui/tests')
const go = shared || changed('go.mod', 'go.sum')
const windows = go || frontend || changed('cmd/gui', 'cmd/winservice', 'cmd/cli/packaging', 'internal/release', 'internal/apprelease',
  'internal/configuration', 'internal/corefetch', 'internal/dashboard', 'internal/downloadprogress', 'internal/winservice')
const server = go || changed('cmd/cli', 'cmd/sign', 'internal', 'shell')
const shell = shared || changed('shell', 'cmd/cli/packaging', 'internal/apprelease')

if (ci) {
  for (const [job, run] of Object.entries({ windows, server, shell })) appendFileSync(process.env.GITHUB_OUTPUT, job + '=' + run + '\n')
} else {
  if (mode !== 'quick' && mode !== 'full') throw Error('Expected quick, full or scope')
  const run = command => {
    console.time(command)
    execFileSync(command, { stdio: 'inherit', shell: true })
    console.timeEnd(command)
  }
  execFileSync('git', ['diff', '--check', base, '--'], { stdio: 'inherit' })
  const desktop = process.platform === 'win32'
  if (frontend) {
    run('pnpm test')
    if (mode === 'full' && desktop) run('pnpm test:browser')
    else if (desktop) run('pnpm --parallel --filter sing-ui --filter sing-man-server run check')
    else if (server) run('pnpm --parallel --filter sing-ui --filter sing-man-gui run check')
    else run('pnpm -r --parallel run check')
  }
  if (desktop && windows) {
    if (mode === 'quick') run('pnpm build:gui')
    run('pnpm test:windows')
    if (mode === 'full') {
      run('node ui/compress.mjs cmd/gui/frontend/dist/assets')
      run('node cmd/gui/tests/webview.cjs')
    }
  }
  if (process.platform === 'linux' && server) {
    run('pnpm build:webui')
    run(mode === 'full' ? 'pnpm test:linux' : 'go test -count=1 ./...')
  }
  if (process.platform === 'linux' && shell) run('bash shell/tests/installer.sh')
  if (windows && !desktop) console.log('Windows checks require Windows.')
  if ((server || shell) && process.platform !== 'linux') console.log('Server and shell checks require Linux.')
}
