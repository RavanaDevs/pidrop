import { writeFileSync } from 'node:fs'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'

// `make dev` runs the Go server here; Vite proxies the API and WebSocket to it.
const goServer = 'http://localhost:8080'

// Vite empties dist/ on every build. Put back the .gitkeep that lets the Go
// server build (with a placeholder page) before the web app is built.
const keepDist: Plugin = {
  name: 'pidrop-keep-dist',
  closeBundle() {
    writeFileSync('dist/.gitkeep', '')
  },
}

export default defineConfig({
  plugins: [react(), tailwindcss(), keepDist],
  server: {
    port: 5173,
    proxy: {
      '/api': goServer,
      '/healthz': goServer,
      '/ws': { target: goServer.replace(/^http/, 'ws'), ws: true },
    },
  },
})
