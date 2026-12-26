<script setup lang="ts">
import { api, token } from '../api'

defineProps<{ role: string }>()
interface Log {
  id: number
  request_id: string
  client_key_id?: string
  upstream_key_id?: string
  provider_id?: string
  provider: string
  channel: string
  user_id?: string
  rank: string
  method: string
  path: string
  model: string
  status_code: number
  upstream_status: number
  attempts: number
  attempts_detail?: { key_id: string; status: number; latency_ms: number }[]
  latency_ms: number
  ttft_ms?: number
  tps?: number
  prompt_tokens?: number
  total_tokens?: number
  error?: string
  created_at: string
}
const emptyFilters = { model: '', request_id: '', user_id: '', provider_id: '', client_key_id: '', upstream_key_id: '', status: '', hours: '', errors: false }
const ids = { request_id: 'ID запроса', user_id: 'ID пользователя', provider_id: 'ID провайдера', client_key_id: 'ID клиентского ключа', upstream_key_id: 'ID ключа пула' }
const idKeys = Object.keys(ids) as (keyof typeof ids)[]
const errorLabels: Record<string, string> = { gateway: 'Шлюз', upstream: 'Провайдер', stream: 'Обрыв потока', unavailable: 'Нет ответа' }
const draft = reactive({ ...emptyFilters })
let filters = { ...emptyFilters }
const logs = shallowRef<Log[]>([])
const selected = shallowRef<Log>()
const opened = ref(false)
const streaming = ref(true)
const connection = ref('Подключение')
const busy = ref(false)
const more = ref(false)
const error = ref('')
const streamError = ref('')
const pageSize = 100
let cursor = 0
let generation = 0
let controller: AbortController | undefined
let retry: ReturnType<typeof setTimeout> | undefined
const format = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 2 })
const time = new Intl.DateTimeFormat('ru-RU', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' })
function number(n?: number, suffix = '') { return n == null ? '—' : format.format(n) + suffix }
function matches(row: Log) {
  return (!filters.errors || row.status_code >= 400 || !!row.error)
    && (!filters.status || row.status_code === Number(filters.status))
    && (!filters.hours || Date.parse(row.created_at) >= Date.now() - Number(filters.hours) * 3600000)
    && (!filters.model || row.model === filters.model)
    && idKeys.every(k => !filters[k] || filters[k] === row[k])
}
function accept(data: string) {
  const row: Log = JSON.parse(data)
  if (!row.id) return
  cursor = Math.max(cursor, row.id)
  if (!matches(row) || logs.value.some(item => item.id === row.id)) return
  const rows = [row, ...logs.value]
  if (rows[1] && rows[1].id > row.id) rows.sort((a, b) => b.id - a.id)
  if (rows.length > 300) {
    rows.length = 300
    more.value = true
  }
  logs.value = rows
}
function disconnect() {
  clearTimeout(retry)
  controller?.abort()
  controller = undefined
}
async function connect(delay = 1000) {
  const { signal } = controller = new AbortController()
  connection.value = 'Подключение'
  try {
    const response = await fetch(`/admin/v1/live?after_id=${cursor}`, {
      headers: { Authorization: `Bearer ${token()}`, Accept: 'text/event-stream' }, signal, cache: 'no-store'
    })
    if (signal.aborted) return
    if (response.status === 401 || response.status === 403) {
      streaming.value = false
      streamError.value = 'Нет доступа к потоку. Проверьте права и срок действия сессии.'
      return
    }
    if (!response.ok || !response.body || !response.headers.get('content-type')?.includes('text/event-stream')) throw new Error(`HTTP ${response.status}`)
    connection.value = 'В эфире'
    streamError.value = ''
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
    let buffer = ''
    while (!signal.aborted) {
      const { done, value } = await reader.read()
      if (done || signal.aborted) break
      const frames = (buffer + value).split(/\r?\n\r?\n/)
      buffer = frames.pop()!
      for (const frame of frames) {
        const data = frame.split(/\r?\n/).filter(line => line.startsWith('data:')).map(line => line.slice(5)).join('\n')
        if (data) accept(data)
      }
      delay = 1000
    }
  } catch (e) {
    if (signal.aborted) return
    streamError.value = String(e)
  }
  if (signal.aborted) return
  controller?.abort()
  connection.value = `Повтор через ${delay / 1000} с`
  retry = setTimeout(() => connect(Math.min(delay * 2, 30000)), delay)
}
async function load(append = false) {
  const current = ++generation
  disconnect()
  busy.value = true
  error.value = streamError.value = ''
  if (!append) {
    filters = { ...draft }
    logs.value = []
    more.value = false
    cursor = 0
  } else streaming.value = false
  const query = new URLSearchParams({ limit: String(pageSize) })
  for (const [k, v] of Object.entries(filters)) if (v) query.set(k, String(v))
  if (append) query.set('before_id', String(logs.value.at(-1)!.id))
  try {
    // A rare filter may match only a very old request. Resume from the global
    // head instead of replaying every unrelated event since that match.
    if (streaming.value && Object.values(filters).some(Boolean)) {
      const head = await api<{ items: Log[] }>('/requests?limit=1')
      if (current !== generation) return
      cursor = head.items[0]?.id ?? 0
    }
    const { items } = await api<{ items: Log[] }>(`/requests?${query}`)
    if (current !== generation) return
    const rows = items ?? []
    logs.value = append ? logs.value.concat(rows) : rows
    more.value = rows.length === pageSize
    if (streaming.value) {
      cursor = Math.max(cursor, rows[0]?.id ?? 0)
      void connect()
    }
  } catch (e) {
    if (current === generation) {
      error.value = String(e)
      streaming.value = false
    }
  } finally {
    if (current === generation) busy.value = false
  }
}
function toggle() {
  streaming.value = !streaming.value
  if (streaming.value) void load()
  else disconnect()
}
function show(row: Log) { selected.value = row; opened.value = true }
function filterBy(key: keyof typeof ids, value: string) {
  draft[key] = value
  opened.value = false
  void load()
}
onMounted(() => load())
onBeforeUnmount(() => { generation++; disconnect() })
</script>

<template>
  <div class="stack">
    <form class="panel stack" @submit.prevent="load()">
      <div class="row">
        <UBadge variant="subtle" :color="!streaming ? 'neutral' : connection === 'В эфире' ? 'success' : 'warning'" icon="i-lucide-radio">{{ streaming ? connection : 'История' }}</UBadge>
        <UButton type="button" variant="outline" color="neutral" :disabled="busy" :icon="streaming ? 'i-lucide-pause' : 'i-lucide-play'" @click="toggle">{{ streaming ? 'Пауза' : 'К прямому эфиру' }}</UButton>
        <span class="muted">Записей: {{ number(logs.length) }} · Время местное</span>
      </div>
      <div class="filters">
        <label>Модель<input v-model.trim="draft.model" placeholder="Точное название"></label>
        <label>HTTP<input v-model.trim="draft.status" inputmode="numeric" pattern="[1-5][0-9]{2}" placeholder="100–599"></label>
        <label>Период<select v-model="draft.hours"><option value="">Вся история</option><option value="1">Час</option><option value="24">Сутки</option><option value="168">7 дней</option><option value="720">30 дней</option><option value="2160">90 дней</option></select></label>
        <label v-for="key in idKeys" :key="key">{{ ids[key] }}<input v-model.trim="draft[key]" placeholder="Любой"></label>
      </div>
      <div class="row">
        <UButton type="submit" icon="i-lucide-search" :loading="busy">Найти</UButton>
        <UButton type="button" color="neutral" variant="ghost" @click="Object.assign(draft, emptyFilters); load()">Сбросить</UButton>
        <UCheckbox v-model="draft.errors" label="Только ошибки" />
      </div>
    </form>
    <p v-if="error || streamError" class="danger" role="alert">{{ error || streamError }}</p>
    <div class="panel stack">
      <div class="scroll">
        <table>
          <thead><tr><th>Время</th><th>HTTP</th><th>Провайдер</th><th>Модель</th><th>Канал</th><th>Ответ</th><th>Токены</th><th>Попытки</th><th>Ошибка</th></tr></thead>
          <tbody>
            <tr v-for="row in logs" :key="row.id" @click="show(row)">
              <td><button class="timestamp" :aria-label="`Запрос ${row.request_id}`">{{ time.format(new Date(row.created_at)) }}</button></td>
              <td><UBadge variant="subtle" :color="row.status_code >= 500 ? 'error' : row.status_code >= 400 ? 'warning' : 'success'">{{ row.status_code }}</UBadge></td>
              <td>{{ row.provider || '—' }}</td><td>{{ row.model || '—' }}</td><td>{{ row.channel }}</td><td>{{ number(row.latency_ms, ' мс') }}</td><td>{{ number(row.total_tokens) }}</td><td>{{ row.attempts }}</td><td class="excerpt">{{ row.error && (errorLabels[row.error] || row.error) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="!logs.length && !error" class="muted">{{ busy ? 'Загрузка журнала…' : 'Запросов по этим условиям нет' }}</p>
      <div v-if="more" class="row"><UButton variant="soft" :loading="busy" @click="load(true)">Загрузить ещё</UButton><small v-if="streaming" class="muted">При просмотре истории эфир приостановится</small></div>
    </div>
    <UModal v-model:open="opened" :title="`Запрос № ${selected?.id}`" :description="selected && new Date(selected.created_at).toLocaleString('ru-RU')">
      <template #body>
        <div v-if="selected" class="stack detail">
          <strong>{{ selected.method }} {{ selected.path }}</strong>
          <p>{{ selected.provider }} · {{ selected.model }} · {{ selected.channel }} · {{ selected.rank }}</p>
          <p v-if="selected.error" class="danger">{{ errorLabels[selected.error] || selected.error }}</p>
          <dl class="metrics">
            <div><dt>Клиент / провайдер</dt><dd>{{ selected.status_code }} / {{ selected.upstream_status || '—' }}</dd></div>
            <div><dt>Время ответа</dt><dd>{{ number(selected.latency_ms, ' мс') }}</dd></div>
            <div><dt>Первый токен</dt><dd>{{ number(selected.ttft_ms, ' мс') }}</dd></div>
            <div><dt>Скорость</dt><dd>{{ number(selected.tps, ' ток/с') }}</dd></div>
            <div><dt>Входные токены</dt><dd>{{ number(selected.prompt_tokens) }}</dd></div>
            <div><dt>Всего токенов</dt><dd>{{ number(selected.total_tokens) }}</dd></div>
          </dl>
          <strong>Попытки · {{ selected.attempts }}</strong>
          <ol v-if="selected.attempts_detail?.length" class="stack">
            <li v-for="(attempt, i) in selected.attempts_detail" :key="i">{{ i + 1 }}. {{ attempt.status || 'Нет ответа' }} · {{ number(attempt.latency_ms, ' мс') }}<div class="muted">{{ attempt.key_id }}</div></li>
          </ol>
          <p v-else class="muted">Детали попыток не записаны</p>
          <strong>Фильтровать журнал по ID</strong>
          <template v-for="key in idKeys" :key="key">
            <button v-if="selected[key]" class="identifier" @click="filterBy(key, selected[key]!)">{{ ids[key] }}<span>{{ selected[key] }}</span></button>
          </template>
        </div>
      </template>
    </UModal>
  </div>
</template>

<style scoped>
.filters,.metrics{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,190px),1fr));gap:14px}
.filters label,.metrics dt{font-size:12px;color:#a6afc2}
.filters input,.filters select{display:block;width:100%;margin-top:5px;color:#e3e7ef}
td{white-space:nowrap;font-variant-numeric:tabular-nums}tbody tr{cursor:pointer}tbody tr:hover{background:#a78bfa10}
.timestamp{background:none;border:none;padding:0;color:#c4b5fd;font-size:12px}
.excerpt{max-width:210px;overflow:hidden;text-overflow:ellipsis;color:#fda4af}
.detail,.identifier{overflow-wrap:anywhere;white-space:normal}.identifier{text-align:left;font-size:12px}.identifier span{display:block;font-family:monospace;color:#c4b5fd}
</style>
