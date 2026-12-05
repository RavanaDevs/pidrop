import { writeFileSync } from 'node:fs'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'
import { VitePWA } from 'vite-plugin-pwa'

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
  plugins: [
    react(),
    tailwindcss(),
    VitePWA({
      strategies: 'injectManifest',
      srcDir: 'src',
      filename: 'sw.ts',
      registerType: 'autoUpdate',
      injectRegister: false, // main.tsx registers it
      injectManifest: { globPatterns: ['**/*.{js,css,html,svg,png,ico}'] },
      manifest: {
        id: '/',
        name: 'PiDrop',
        short_name: 'PiDrop',
        description: 'Send files, photos, text and links between your devices.',
        start_url: '/',
        scope: '/',
        display: 'standalone',
        theme_color: '#4f46e5',
        background_color: '#f5f5f5',
        icons: [
          { src: 'pwa-64x64.png', sizes: '64x64', type: 'image/png' },
          { src: 'pwa-192x192.png', sizes: '192x192', type: 'image/png' },
          { src: 'pwa-512x512.png', sizes: '512x512', type: 'image/png' },
          { src: 'maskable-icon-512x512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
        ],
        // PiDrop in the Windows and Android share menus. Only an installed
        // app can register; the service worker receives the POST.
        share_target: {
          action: '/share',
          method: 'POST',
          enctype: 'multipart/form-data',
          params: {
            title: 'title',
            text: 'text',
            url: 'url',
            files: [{ name: 'files', accept: ['*/*'] }],
          },
        },
      },
    }),
    keepDist,
  ],
  server: {
    port: 5173,
    proxy: {
      '/api': goServer,
      '/healthz': goServer,
      '/ws': { target: goServer.replace(/^http/, 'ws'), ws: true },
    },
  },
})
