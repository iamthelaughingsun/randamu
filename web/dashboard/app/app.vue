<script setup lang="ts">
import { api, setToken, token } from './api'
import { LazyOverview, LazyAnalytics, LazyLive, LazyUsers, LazyPool, LazyProviders, LazyClientKeys, LazyAgentSettings, LazyGame, LazyContent, LazyAlerts, LazyStaff, LazyAudit } from '#components'

interface Identity { role: string; telegram_id: number; permissions: string[] }
interface Telegram { initData: string; ready(): void; expand(): void }
const roles: Record<string, string> = { owner: 'Владелец', admin: 'Администратор', moderator: 'Модератор', support: 'Поддержка' }
const pages = [
  ['overview', 'Обзор', 'i-lucide-layout-dashboard', 'Мониторинг', 'analytics'],
  ['analytics', 'Аналитика', 'i-lucide-chart-no-axes-combined', 'Мониторинг', 'analytics'],
  ['live', 'Запросы', 'i-lucide-activity', 'Мониторинг', 'live'],
  ['users', 'Пользователи', 'i-lucide-users', 'Ресурсы', 'accounts'],
  ['pool', 'Пул ключей', 'i-lucide-layers', 'Ресурсы', 'upstream-keys/overview'],
  ['providers', 'Провайдеры', 'i-lucide-network', 'Ресурсы', 'providers'],
  ['clients', 'Клиентские ключи', 'i-lucide-key-round', 'Ресурсы', 'client-keys'],
  ['agent', 'ИИ-агент', 'i-lucide-bot', 'Платформа', 'agent'],
  ['game', 'Персонажи', 'i-lucide-cat', 'Платформа', 'game'],
  ['content', 'Гайды и новости', 'i-lucide-book-open', 'Платформа', 'content'],
  ['alerts', 'Уведомления', 'i-lucide-bell', 'Управление', 'alerts'],
  ['staff', 'Команда', 'i-lucide-shield-check', 'Управление', 'staff'],
  ['audit', 'Аудит', 'i-lucide-history', 'Управление', 'audit'],
] as const
const views: Record<string, Component> = {
  overview: LazyOverview, analytics: LazyAnalytics, live: LazyLive, users: LazyUsers, pool: LazyPool,
  providers: LazyProviders, clients: LazyClientKeys, agent: LazyAgentSettings, game: LazyGame,
  content: LazyContent, alerts: LazyAlerts, staff: LazyStaff, audit: LazyAudit,
}
const me = ref<Identity>()
const available = computed(() => pages.filter(p => me.value?.permissions.includes(`GET /admin/v1/${p[4]}`)))
const selected = ref('overview')
const current = computed(() => available.value.find(p => p[0] === selected.value) ?? available.value[0])
const drawer = ref(false)
const refreshing = ref(0)
const password = ref('')
const error = ref('')
const busy = ref(false)
const query = ref('')
const searchOpen = ref(false)
const results = computed(() => available.value.filter(p => p[1].toLowerCase().includes(query.value.toLowerCase().trim())))
function navigate(id: string) {
  if (!available.value.some(p => p[0] === id)) return
  selected.value = id
  history.replaceState(null, '', `${location.pathname}?view=${id}`)
  searchOpen.value = drawer.value = false
  query.value = ''
  window.scrollTo(0, 0)
}
function logout() {
  setToken('')
  me.value = undefined
  drawer.value = searchOpen.value = false
  password.value = ''
}
async function login(initData?: string) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (initData) setToken((await api<{token: string}>('/auth/telegram', 'POST', {init_data:initData})).token)
    else if (password.value) setToken(password.value.trim())
    const identity = await api<Identity>('/me')
    me.value = identity
    password.value = ''
    selected.value = new URLSearchParams(location.search).get('view') ?? 'overview'
  } catch (e) {
    logout()
    error.value = e instanceof Error ? e.message : 'Вход не выполнен'
  } finally { busy.value = false }
}
function keydown(e: KeyboardEvent) {
  if (e.key === 'Escape') drawer.value = false
  if (me.value && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    searchOpen.value = !searchOpen.value
  }
}
onMounted(async () => {
  localStorage.removeItem('randamu_admin_token')
  window.addEventListener('session-expired', logout)
  window.addEventListener('keydown', keydown)
  if (location.hash.includes('tgWebAppData=')) {
    const script = document.createElement('script')
    script.src = 'https://telegram.org/js/telegram-web-app.js'
    script.onload = () => {
      const app = (window as Window & { Telegram?: { WebApp: Telegram } }).Telegram?.WebApp
      app?.ready(); app?.expand()
      if (app?.initData) login(app.initData)
    }
    script.onerror = () => { error.value = 'Не удалось подключиться к Telegram.' }
    document.head.appendChild(script)
  } else if (token()) await login()
})
onBeforeUnmount(() => {
  window.removeEventListener('session-expired', logout)
  window.removeEventListener('keydown', keydown)
})
</script>

<template>
  <UApp>
    <main v-if="!me" class="login-screen">
      <form class="panel stack sign-in" @submit.prevent="login()">
        <div class="wordmark"><span>R</span>randamu <small>Console</small></div>
        <div><h1>Вход в управление</h1><p class="muted">Откройте мини-приложение из Telegram под своей учётной записью или введите токен владельца.</p></div>
        <label>Токен владельца<input v-model="password" type="password" required autocomplete="current-password" placeholder="Введите токен"></label>
        <p v-if="error" class="danger" role="alert">{{ error }}</p>
        <UButton size="xl" block type="submit" :loading="busy" trailing-icon="i-lucide-arrow-right">Войти</UButton>
      </form>
    </main>
    <template v-else>
      <button v-if="drawer" class="drawer-overlay" aria-label="Закрыть меню" @click="drawer = false" />
      <aside class="rail" :class="{ expanded:drawer }">
        <div class="wordmark"><span>R</span>randamu <small>Console</small></div>
        <button class="quick" @click="searchOpen = true"><UIcon name="i-lucide-search"/>Поиск раздела<kbd>⌘ K</kbd></button>
        <nav>
          <template v-for="(item,i) in available" :key="item[0]">
            <h4 v-if="available[i-1]?.[3] !== item[3]">{{ item[3] }}</h4>
            <button :aria-current="current?.[0] === item[0] ? 'page' : undefined" @click="navigate(item[0])">
              <UIcon :name="item[2]"/>{{ item[1] }}
            </button>
          </template>
        </nav>
        <footer><div class="avatar">{{ roles[me.role]?.[0] }}</div><div>{{ roles[me.role] }}<small>{{ me.telegram_id ? `TG ${me.telegram_id}` : 'Вход по токену' }}</small></div>
          <UButton variant="ghost" color="neutral" aria-label="Выйти" icon="i-lucide-log-out" @click="logout"/>
        </footer>
      </aside>
      <div v-if="current" class="workbench">
        <header class="topnav">
          <UButton class="hamburger" icon="i-lucide-menu" variant="ghost" color="neutral" aria-label="Меню" @click="drawer = true"/>
          <span class="muted">{{ current[3] }}</span><UIcon name="i-lucide-chevron-right" class="muted"/>{{ current[1] }}
          <UButton color="neutral" variant="ghost" aria-label="Обновить данные" icon="i-lucide-refresh-cw" @click="refreshing++"/>
        </header>
        <main class="console-page">
          <h1>{{ current[1] }}</h1>
          <NuxtErrorBoundary :key="`${current[0]}-${refreshing}`">
            <component :is="views[current[0]]" :role="me.role" @navigate="navigate" />
            <template #error="{clearError}"><div class="panel stack"><p>Не удалось открыть раздел.</p><UButton @click="clearError()">Повторить</UButton></div></template>
          </NuxtErrorBoundary>
        </main>
      </div>
      <p v-else class="panel">Нет доступных разделов. Обратитесь к владельцу.</p>
      <UModal v-model:open="searchOpen" title="Перейти в раздел">
        <template #body><div class="stack"><input v-model="query" autofocus placeholder="Название раздела" @keydown.enter="results[0] && navigate(results[0][0])">
          <UButton v-for="item in results" :key="item[0]" variant="ghost" color="neutral" :icon="item[2]" @click="navigate(item[0])">{{ item[1] }}</UButton>
          <p v-if="!results.length">Раздел не найден</p>
        </div></template>
      </UModal>
    </template>
  </UApp>
</template>
