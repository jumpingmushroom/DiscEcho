import { sveltekit } from '@sveltejs/kit/vite';
import { SvelteKitPWA } from '@vite-pwa/sveltekit';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [
    sveltekit(),
    SvelteKitPWA({
      registerType: 'prompt',
      strategies: 'generateSW',
      injectRegister: false,
      // Absolute, or the SW registers relative to the current route
      // (/jobs/sw.js), which the SPA fallback answers with index.html.
      scope: '/',
      base: '/',
      manifest: {
        name: 'DiscEcho',
        short_name: 'DiscEcho',
        description: 'Self-hosted optical-disc archival.',
        start_url: '/',
        scope: '/',
        display: 'standalone',
        orientation: 'portrait',
        theme_color: '#00d68f',
        background_color: '#000000',
        icons: [
          {
            src: '/icons/icon-192.png',
            sizes: '192x192',
            type: 'image/png',
            purpose: 'any maskable',
          },
          {
            src: '/icons/icon-512.png',
            sizes: '512x512',
            type: 'image/png',
            purpose: 'any maskable',
          },
        ],
      },
      workbox: {
        globPatterns: ['**/*.{js,css,html,svg,png,woff2,webmanifest}'],
        navigateFallback: '/',
        navigateFallbackDenylist: [/^\/api\//],
        cleanupOutdatedCaches: true,
        clientsClaim: true,
        skipWaiting: false,
        runtimeCaching: [
          {
            urlPattern: /^\/api\//,
            handler: 'NetworkOnly',
          },
        ],
      },
      devOptions: {
        enabled: false,
      },
    }),
  ],
  server: {
    proxy: {
      '/api': 'http://localhost:8088',
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./vitest.setup.ts'],
    include: ['src/**/*.{test,spec}.{ts,js}'],
    globals: true,
  },
  // SvelteKit's plugin resolves "svelte" with the SSR conditions by
  // default, which prevents onMount from firing in jsdom tests. When
  // running under vitest, prefer the browser export so component
  // lifecycle hooks behave like they would in a real browser.
  resolve: {
    conditions: process.env.VITEST ? ['browser'] : [],
  },
});
