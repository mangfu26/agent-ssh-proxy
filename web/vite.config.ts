import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import type { IncomingMessage } from 'node:http'
import type { ClientRequest } from 'node:http'

const backend = 'http://127.0.0.1:8080'

/**
 * Backend enforces same-origin. In development the page is served by Vite on
 * another origin, so rewrite Origin/Referer to the backend origin for proxied
 * API calls. This only affects the dev proxy; production serves static assets
 * from the Go server itself.
 */
function rewriteOrigin(proxy: {
  on(event: 'proxyReq', handler: (proxyReq: ClientRequest, req: IncomingMessage) => void): void
}) {
  proxy.on('proxyReq', (proxyReq) => {
    proxyReq.setHeader('Origin', backend)
    proxyReq.setHeader('Referer', `${backend}/`)
  })
}

export default defineConfig({
  plugins: [vue()],
  base: './',
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: true,
    sourcemap: false,
    chunkSizeWarningLimit: 900,
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ['vue', 'vue-router'],
          icons: ['lucide-vue-next'],
        },
      },
    },
  },
  server: {
    port: 5173,
    strictPort: false,
    proxy: {
      // Vite's http-proxy streams responses as-is (no response buffering), so
      // the SSE stream at /api/events is forwarded event-by-event. Do not add
      // compression or buffering to this proxy: flushed frames must reach the
      // browser immediately. Origin/Referer are rewritten on all /api requests
      // so the backend's same-origin check accepts the dev page.
      '/api': { target: backend, changeOrigin: true, configure: rewriteOrigin },
      '/mcp': { target: backend, changeOrigin: true, configure: rewriteOrigin },
      '/healthz': { target: backend, changeOrigin: true, configure: rewriteOrigin },
    },
  },
})
