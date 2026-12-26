import { copyFile, cp, mkdir } from 'node:fs/promises'

const dist = '../../internal/webui/dist'
await mkdir(`${dist}/assets`, { recursive: true })
await cp('.output/public/assets/console', `${dist}/assets/console`, { recursive: true })
await copyFile('.output/public/index.html', `${dist}/admin.html`)
