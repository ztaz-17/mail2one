import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Базовый путь совпадает с nginx и куки: /mail2one/.
// В dev-режиме Vite сам проксирует API на Go-ядро.
export default defineConfig({
  base: process.env.MAIL2ONE_BASE_PATH || '/mail2one/',
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5174,
    strictPort: true,
    allowedHosts: true,
    proxy: {
      '/mail2one/api': {
        target: 'http://127.0.0.1:8090',
        changeOrigin: false,
        rewrite: (path) => path.replace(/^\/mail2one\/api/, '/api')
      }
    }
  },
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    sourcemap: false
  }
})
