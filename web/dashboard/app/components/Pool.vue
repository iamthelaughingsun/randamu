<script setup lang="ts">
import { api } from '../api'

const props = defineProps<{ role: string }>()
interface Provider { id: string; name: string; enabled: boolean }
interface Entry {
  id: string; provider_id: string; owner_user_id?: string; fingerprint: string; label: string
  status: string; cooldown_until?: string; last_checked_at?: string; check_result: string
  last_used_at?: string; total_requests: number; consecutive_failures: number
  daily_tokens: number; tokens_today: number; capacity: number; remaining: number | null
}
interface Report {
  imported: number; failed: number; duplicates: number; errors: { row: number; message: string }[]
}
const checks: Record<string, string> = {
  unknown: 'Не проверен', ok: 'Доступен', denied: 'Нет доступа', rate_limited: 'Лимит запросов',
  blocked: 'Небезопасный адрес', unreachable: 'Нет соединения', provider_error: 'Ошибка API',
  provider_disabled: 'Провайдер отключён', decrypt_error: 'Ошибка расшифровки',
}
const states: Record<string, string> = { active: 'Активен', invalid: 'Недействителен', disabled: 'Отключён', cooldown: 'Пауза' }
const providers = ref(new Map<string, Provider>())
const entries = ref<Entry[]>([])
const chosen = ref<string[]>([])
const search = ref('')
const provider = ref('')
const status = ref('')
const health = ref('')
const busy = ref(false)
const error = ref('')
const notice = ref('')
const report = ref<Report>()
const panel = ref('')
const limit = ref(0)
const now = ref(Date.now())
const canManage = computed(() => ['owner', 'admin'].includes(props.role))
const emptyKey = () => ({ provider_id: provider.value, api_key: '', owner_user_id: '', label: '', daily_tokens: 0 })
const draft = ref(emptyKey())
const state = (k: Entry) => k.status === 'active' && k.cooldown_until && Date.parse(k.cooldown_until) > now.value ? 'cooldown' : k.status
const date = (value?: string) => value ? new Date(value).toLocaleString('ru-RU') : '—'
const visible = computed(() => {
  const query = search.value.toLowerCase().trim()
  return entries.value.filter(k => (!provider.value || provider.value === k.provider_id) &&
    (!status.value || status.value === state(k)) && (!health.value || health.value === k.check_result) &&
    (!query || `${k.label} ${k.fingerprint} ${k.owner_user_id || ''} ${k.id}`.toLowerCase().includes(query)))
})
watch([provider, search, status, health], () => { chosen.value = [] })
async function run(fn: () => Promise<void>) {
  busy.value = true
  error.value = notice.value = ''
  report.value = undefined
  try { await fn() } catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
async function load() {
  const [list, keys] = await Promise.all([api<Provider[]>('/providers'), api<Entry[]>('/upstream-keys/overview')])
  providers.value = new Map(list.map(p => [p.id, p]))
  entries.value = keys
  now.value = Date.now()
  chosen.value = []
}
function add() {
  run(async () => {
    await api('/upstream-keys', 'POST', draft.value)
    draft.value = emptyKey()
    panel.value = ''
    notice.value = 'Ключ добавлен'
    await load()
  })
}
function remove(k: Entry) {
  if (!confirm(`Безвозвратно удалить ключ ${k.fingerprint.slice(0, 12)}…?`)) return
  run(async () => {
    await api(`/upstream-keys/${k.id}`, 'DELETE')
    await load()
  })
}
function bulk(action: string, ids = chosen.value) {
  const labels: Record<string, string> = { enable: 'Включить и снять паузу', disable: 'Отключить', limit: `Установить суточный лимит ${limit.value}` }
  if (action !== 'check' && !confirm(`${labels[action]}? Выбрано ключей: ${ids.length}.`)) return
  run(async () => {
    const size = action === 'check' ? 16 : 1000
    let processed = 0
    try {
      for (let i = 0; i < ids.length; i += size) {
        notice.value = `Обработано: ${processed} из ${ids.length}`
        const result = await api<{ processed: number }>('/upstream-keys/bulk', 'POST', {
          ids: ids.slice(i, i + size), action, daily_tokens: action === 'limit' ? limit.value : undefined,
        })
        processed += result.processed
      }
    } finally {
      notice.value = `Обработано: ${processed} из ${ids.length}`
      await load()
    }
  })
}
function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  run(async () => {
    if (file.size > 1048576) throw new Error('Размер файла превышает 1 МиБ')
    const format = file.name.split('.').pop()?.toLowerCase()
    report.value = await api<Report>('/upstream-keys/import', 'POST', { provider_id: provider.value, format, content: await file.text() })
    await load()
  })
}
function download() {
  const scope = providers.value.get(provider.value)?.name || 'все провайдеры'
  if (!confirm(`Скачать CSV с открытыми секретами (${scope})? Фильтры кроме провайдера не применяются.`)) return
  run(async () => {
    const csv = await api<string>(`/upstream-keys/export?provider_id=${provider.value}`)
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
    link.download = `randamu-${new Date().toISOString().slice(0, 10)}.csv`
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 1000)
  })
}
onMounted(() => run(load))
</script>

<template>
  <div class="stack">
    <div class="row">
      <select v-model="provider" aria-label="Провайдер" :disabled="busy"><option value="">Все провайдеры</option><option v-for="p in providers.values()" :key="p.id" :value="p.id">{{ p.name }}</option></select>
      <select v-model="status" aria-label="Статус"><option value="">Все статусы</option><option v-for="(name, key) in states" :key="key" :value="key">{{ name }}</option></select>
      <select v-model="health" aria-label="Результат проверки"><option value="">Все проверки</option><option v-for="(name, key) in checks" :key="key" :value="key">{{ name }}</option></select>
      <input v-model="search" type="search" placeholder="Метка, отпечаток, ID" aria-label="Поиск ключа">
      <UButton variant="soft" :loading="busy" @click="run(load)">Обновить</UButton>
    </div>
    <div class="row">
      <strong>Найдено: {{ visible.length }} из {{ entries.length }}</strong>
      <UButton v-if="canManage && !panel" :disabled="busy" @click="draft = emptyKey(); panel = 'add'">Добавить ключ</UButton>
      <template v-if="role === 'owner'">
        <UButton v-if="!panel" variant="outline" :disabled="busy" @click="panel = 'import'">Импорт</UButton>
        <UButton variant="ghost" :disabled="busy" @click="download">Экспорт CSV</UButton>
      </template>
    </div>
    <p v-if="error" class="danger" role="alert">{{ error }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <form v-if="panel === 'add' && canManage" class="panel stack" @submit.prevent="add">
      <div class="grid2">
        <label>Провайдер<select v-model="draft.provider_id" required><option disabled value="">Выберите провайдера</option><option v-for="p in providers.values()" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
        <label>Секретный ключ<input v-model.trim="draft.api_key" autocomplete="off" type="password" required></label>
        <label>Метка<input v-model.trim="draft.label"></label>
        <label>UUID владельца (необязательно)<input v-model.trim="draft.owner_user_id"></label>
        <label>Токенов в сутки (0 — по провайдеру)<input v-model.number="draft.daily_tokens" type="number" min="0" max="9007199254740991" required></label>
      </div>
      <div class="row"><UButton type="submit" :loading="busy">Добавить</UButton><UButton variant="ghost" :disabled="busy" @click="draft = emptyKey(); panel = ''">Отмена</UButton></div>
    </form>
    <section v-if="panel === 'import' && role === 'owner'" class="panel stack">
      <p>До 1000 ключей, 1 МиБ. Для TXT (ключ на строку) выберите провайдера в фильтре. CSV и JSON могут содержать своего провайдера.</p>
      <div class="row"><input type="file" accept=".txt,.json,.csv" :disabled="busy" aria-label="Загрузить ключи" @change="upload"><UButton variant="ghost" @click="panel = ''">Закрыть</UButton></div>
    </section>
    <section v-if="report" class="panel">
      Добавлено: {{ report.imported }} · Повторов: {{ report.duplicates }} · Ошибок: {{ report.failed }}
      <p v-for="item in report.errors" :key="item.row" class="danger">Строка {{ item.row }}: {{ item.message }}</p>
    </section>
    <div v-if="canManage && chosen.length" class="panel stack">
      <div class="row">
        <strong>Выбрано: {{ chosen.length }}</strong>
        <UButton :disabled="busy" @click="bulk('check')">Проверить</UButton>
        <UButton variant="soft" :disabled="busy" @click="bulk('enable')">Включить</UButton>
        <UButton variant="soft" color="warning" :disabled="busy" @click="bulk('disable')">Отключить</UButton>
      </div>
      <form class="row" @submit.prevent="bulk('limit')">
        <label>Токенов в сутки <input v-model.number="limit" type="number" min="0" max="9007199254740991" required></label>
        <UButton type="submit" variant="outline" :disabled="busy">Применить лимит</UButton>
        <small class="muted">0 — значение провайдера</small>
      </form>
    </div>
    <div class="panel scroll">
      <table>
        <thead><tr>
          <th v-if="canManage"><input type="checkbox" aria-label="Выбрать все найденные" :disabled="busy || !visible.length" :checked="!!visible.length && chosen.length === visible.length" :indeterminate="!!chosen.length && chosen.length < visible.length" @change="chosen = chosen.length === visible.length ? [] : visible.map(k => k.id)"></th>
          <th>Ключ</th><th>Статус</th><th>Проверка</th><th>Токены сегодня</th><th>Запросы</th><th v-if="canManage">Действия</th>
        </tr></thead>
        <tbody>
          <tr v-for="k in visible" :key="k.id">
            <td v-if="canManage"><input v-model="chosen" type="checkbox" :value="k.id" :disabled="busy" :aria-label="`Выбрать ${k.fingerprint.slice(0, 12)}`"></td>
            <td><strong>{{ providers.get(k.provider_id)?.name }}</strong> {{ k.label }}<br><code :title="k.id">{{ k.fingerprint.slice(0, 12) }}…</code><small v-if="k.owner_user_id" :title="k.owner_user_id"> · {{ k.owner_user_id.slice(0, 8) }}</small></td>
            <td><UBadge :color="state(k) === 'active' ? 'success' : k.status === 'invalid' ? 'error' : 'neutral'" variant="soft">{{ states[state(k)] }}</UBadge><small v-if="state(k) === 'cooldown'">до {{ date(k.cooldown_until) }}</small><small v-if="!providers.get(k.provider_id)?.enabled">Провайдер отключён</small><small v-if="k.consecutive_failures">Ошибок подряд: {{ k.consecutive_failures }}</small></td>
            <td><UBadge :color="k.check_result === 'ok' ? 'success' : k.check_result === 'unknown' ? 'neutral' : 'warning'" variant="subtle">{{ checks[k.check_result] }}</UBadge><small>{{ date(k.last_checked_at) }}</small></td>
            <td>{{ k.tokens_today.toLocaleString('ru-RU') }} / {{ k.capacity ? k.capacity.toLocaleString('ru-RU') : '—' }}<small>Осталось: {{ k.remaining?.toLocaleString('ru-RU') ?? '—' }}</small><small>Лимит: {{ k.daily_tokens || 'по провайдеру' }}</small></td>
            <td>{{ k.total_requests.toLocaleString('ru-RU') }}<small>{{ date(k.last_used_at) }}</small></td>
            <td v-if="canManage"><div class="row">
              <UButton size="sm" variant="soft" :disabled="busy" @click="bulk('check', [k.id])">Проверить</UButton>
              <UButton size="sm" color="error" variant="ghost" :disabled="busy" @click="remove(k)">Удалить</UButton>
            </div></td>
          </tr>
        </tbody>
      </table>
      <p v-if="!busy && !visible.length" class="muted">Ключи не найдены</p>
    </div>
    <p class="muted">Сутки по UTC. Остаток рассчитан по наблюдаемой квоте или заданной ёмкости. Проверка запрашивает список моделей по публичному HTTPS без генерации и не меняет статус ключа.</p>
  </div>
</template>

<style scoped>
.grid2 label { display: grid; gap: .4rem; }
td small { display: block; opacity: .7; white-space: nowrap; }
input[type=checkbox] { width: 1rem; height: 1rem; }
</style>
