export default defineNuxtConfig({
  compatibilityDate: '2025-11-01',
  ssr: false,
  devtools: { enabled: false },
  telemetry: false,
  modules: ['@nuxt/ui'],
  css: ['~/console.css'],
  ui: { fonts: false, colorMode: false },
  icon: { clientBundle: { scan: true }, provider: 'none' },
  app: {
    buildAssetsDir: '/assets/console/',
    head: {
      title: 'Randamu · Управление',
      htmlAttrs: { lang: 'ru', class: 'dark' },
      meta: [{ name: 'robots', content: 'noindex,nofollow' }],
    },
  },
  experimental: { appManifest: false },
  nitro: { devProxy: { '/admin/v1': { target: 'http://localhost:8080/admin/v1', changeOrigin: true } } },
})
