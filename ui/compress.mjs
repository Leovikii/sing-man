import { readdirSync, readFileSync, unlinkSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'

// Only the release build embeds compressed assets. Keep normal Vite output for browser tests.
const dir = process.argv[2]
if (!['cmd/gui/frontend/dist/assets', 'cmd/cli/assets/dist/assets'].includes(dir)) throw Error('Invalid build directory')
for (const file of readdirSync(dir, { withFileTypes: true })) {
  if (!file.isFile() || !/\.(css|js)$/.test(file.name)) continue
  const path = join(dir, file.name)
  writeFileSync(path + '.gz', gzipSync(readFileSync(path), { level: 9 }))
  unlinkSync(path)
}
