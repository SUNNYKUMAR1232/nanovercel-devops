import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'
import { readFile, rename, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'

// Keep public URLs unchanged. NanoVercel handles both gzip and identity clients.
const compactAssets: Plugin = {
  name: 'nanovercel-compact-assets',
  apply: (_, env) => env.command === 'build' && env.mode === 'compact',
  async writeBundle({ dir }, bundle) {
    if (!dir) throw new Error('Compact builds require an output directory')
    let original = 0
    let compressed = 0
    for (const file of Object.keys(bundle)) {
      if (!/^assets\/[\w.-]+\.(js|css)$/.test(file)) continue
      const path = join(dir, file)
      const input = await readFile(path)
      const packed = gzipSync(input, { level: 9 })
      if (packed.length >= input.length) continue
      await writeFile(path, packed)
      await rename(path, path + '.gz')
      original += input.length
      compressed += packed.length
    }
    console.log(`Compact assets: ${original} bytes → ${compressed} bytes`)
  },
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), compactAssets],
  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
    },
  },
})
