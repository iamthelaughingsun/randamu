<script setup lang="ts">
import { api } from '../api'
import { MetricChart, num, ratio, useReport } from './Analytics.vue'

defineProps<{ role: string }>()
const emit = defineEmits<{ navigate: [page: 'analytics' | 'live' | 'pool'] }>()
interface Health {
  uptime_seconds: number; goroutines: number; heap_bytes: number; db_ms: number
  db_total: number; db_idle: number; db_max: number; audit_dropped: number; in_flight: number
}
const { data, updated, pending, error, refresh } = useReport()
const health = shallowRef<Health>()
const healthError = ref('')
const checking = ref(false)
const activePools = computed(() => data.value?.pool.filter(pool => pool.enabled) ?? [])
const ready = computed(() => activePools.value.reduce((n, pool) => n + pool.active, 0))
const risks = computed(() => activePools.value.flatMap(pool => {
  const messages: string[] = []
  if (!pool.active) messages.push('нет доступных ключей')
  if (pool.invalid) messages.push(`невалидных ключей: ${pool.invalid}`)
  if (pool.capacity && !pool.unknown_capacity) {
    if (pool.used_today >= pool.capacity * 0.85) messages.push(`осталось ${ratio(Math.max(0, pool.capacity - pool.used_today), pool.capacity)} квоты`)
    else if (pool.forecast_24h > pool.capacity) messages.push('прогноз расхода выше суточного лимита')
  }
  return messages.length ? [`${pool.name}: ${messages.join(' · ')}`] : []
}))
const uptime = computed(() => {
  const seconds = health.value?.uptime_seconds ?? 0
  return `${Math.floor(seconds / 86400)} д ${Math.floor(seconds / 3600) % 24} ч ${Math.floor(seconds / 60) % 60} мин`
})
async function checkHealth() {
  if (checking.value) return
  checking.value = true
  try {
    health.value = await api<Health>('/health')
    healthError.value = ''
  } catch (e) {
    health.value = undefined
    healthError.value = String(e)
  } finally { checking.value = false }
}
function reload() {
  if (document.hidden) return
  if (!pending.value) void refresh()
  void checkHealth()
}
let timer: ReturnType<typeof setInterval>
onMounted(() => {
  void checkHealth()
  timer = setInterval(reload, 60000)
  document.addEventListener('visibilitychange', reload)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  document.removeEventListener('visibilitychange', reload)
})
</script>

<template>
  <div class="stack overview">
    <div class="row">
      <UBadge v-if="health" variant="subtle" color="success" icon="i-lucide-database">База на связи · {{ num(health.db_ms, ' мс') }}</UBadge>
      <UBadge v-else-if="healthError" variant="subtle" color="error">Проверка сервиса не пройдена</UBadge>
      <span class="muted">За 24 часа <template v-if="updated">· Срез в {{ updated }}</template></span>
      <UButton class="refresh" color="neutral" variant="outline" icon="i-lucide-refresh-cw" :loading="pending || checking" @click="reload">Обновить</UButton>
    </div>
    <p v-if="error" class="danger" role="alert">{{ error }}</p>
    <p v-if="healthError" class="danger" role="alert">{{ healthError }}</p>
    <USkeleton v-if="pending && !data" class="h-72 w-full" />
    <template v-if="data">
      <div class="kpis">
        <section class="panel kpi"><div>Пользователи<UIcon name="i-lucide-users" /></div><strong>{{ num(data.users.total) }}</strong><small>За 5 мин: {{ num(data.users.online) }} · Новых: {{ num(data.users.registrations) }}</small></section>
        <section class="panel kpi"><div>Запросы<UIcon name="i-lucide-activity" /></div><strong>{{ num(data.summary.requests) }}</strong><small>В работе: {{ num(health?.in_flight) }} · p95: {{ num(data.summary.p95_ms, ' мс') }}</small></section>
        <section class="panel kpi"><div>Токены<UIcon name="i-lucide-layers" /></div><strong>{{ num(data.summary.tokens) }}</strong><small>Вход: {{ num(data.economics.input_tokens) }} · Выход: {{ num(data.economics.output_tokens) }}</small></section>
        <section class="panel kpi"><div>Успешность<UIcon name="i-lucide-check-check" /></div><strong>{{ ratio(data.summary.requests - data.summary.errors, data.summary.requests) }}</strong><small>Ошибки: {{ num(data.summary.errors) }} · Повторы: {{ num(data.summary.retries) }}</small></section>
      </div>
      <section v-if="risks.length || !activePools.length || health?.audit_dropped || data.suspicious.length" class="panel warnings">
        <h3><UIcon name="i-lucide-triangle-alert" /> Требует внимания</h3>
        <p v-if="!activePools.length">Нет включённых провайдеров</p>
        <p v-for="risk in risks" :key="risk">{{ risk }}</p>
        <p v-if="health?.audit_dropped">Потеряно записей аудита: {{ num(health.audit_dropped) }}</p>
        <p v-if="data.suspicious.length">Аномальная активность в запросах пользователей. Подробности в аналитике ошибок.</p>
      </section>
      <div class="grid2">
        <section class="panel stack">
          <div class="row"><h3>Трафик за сутки</h3><UButton size="sm" variant="ghost" trailing-icon="i-lucide-arrow-up-right" @click="emit('navigate', 'analytics')">Аналитика</UButton></div>
          <MetricChart :rows="data.timeline" :metrics="['requests', 'errors']" title="Запросы и ошибки по часам" />
        </section>
        <section class="panel stack">
          <div class="row"><h3>Запросы по провайдерам</h3><UButton v-if="role !== 'support'" size="sm" variant="ghost" trailing-icon="i-lucide-arrow-up-right" @click="emit('navigate', 'live')">Журнал</UButton></div>
          <MetricChart v-if="data.providers.length" bars :rows="data.providers" :metrics="['requests','errors']" title="Запросы и ошибки провайдеров" />
          <p v-else class="muted blank">За сутки нет запросов к провайдерам</p>
        </section>
      </div>
      <section class="panel stack">
        <div class="row"><h3>Пул ключей</h3><UBadge variant="soft" :color="ready ? 'success' : 'error'">Готово: {{ num(ready) }}</UBadge><UButton v-if="role === 'owner' || role === 'admin'" variant="ghost" size="sm" trailing-icon="i-lucide-arrow-up-right" @click="emit('navigate', 'pool')">Управление</UButton></div>
        <div v-if="data.pool.length" class="scroll"><table>
          <thead><tr><th>Провайдер</th><th>Доступны</th><th>На паузе</th><th>Невалидны</th><th>Расход с 00:00 UTC</th><th>Суточная ёмкость</th><th>Загрузка</th></tr></thead>
          <tbody><tr v-for="pool in data.pool" :key="pool.id">
            <td>{{ pool.name }} <UBadge v-if="!pool.enabled" variant="soft" color="neutral">Отключён</UBadge></td>
            <td>{{ pool.enabled ? num(pool.active) : '—' }}</td><td>{{ num(pool.cooling) }}</td><td :class="{danger: pool.invalid}">{{ num(pool.invalid) }}</td><td>{{ num(pool.used_today) }}</td>
            <td>{{ pool.unknown_capacity ? `Неизвестно для ${pool.unknown_capacity} кл.` : num(pool.capacity) }}</td>
            <td><div v-if="pool.capacity && !pool.unknown_capacity" class="meter"><progress :max="pool.capacity" :value="pool.used_today" aria-label="Расход суточной квоты" />{{ ratio(pool.used_today, pool.capacity) }}</div><template v-else>—</template></td>
          </tr></tbody>
        </table></div>
        <p v-else class="muted">Провайдеры не настроены</p>
      </section>
    </template>
    <section v-if="health" class="panel stack">
      <h3>Состояние сервиса</h3>
      <dl class="service">
        <div><dt>Время работы</dt><dd>{{ uptime }}</dd></div>
        <div><dt>Память Go</dt><dd>{{ num(health.heap_bytes / 1048576, ' МиБ') }}</dd></div>
        <div><dt>Горутины</dt><dd>{{ num(health.goroutines) }}</dd></div>
        <div><dt>Соединения БД</dt><dd>{{ num(health.db_total) }} / {{ num(health.db_max) }}</dd></div>
        <div><dt>Свободные соединения</dt><dd>{{ num(health.db_idle) }}</dd></div>
      </dl>
    </section>
  </div>
</template>

<style scoped>
.overview{font-variant-numeric:tabular-nums}.refresh{margin-left:auto}.kpis,.service{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,190px),1fr));gap:14px}.kpi{display:grid;gap:12px;align-content:start;background-image:linear-gradient(125deg,#a78bfa09,transparent)}.kpi div{display:flex;align-items:center;justify-content:space-between;color:#c1c6d6;font-size:13px}.kpi div span{color:#b29bfa;font-size:18px}.kpi strong{font-size:clamp(22px,2.1vw,32px);letter-spacing:-.04em;line-height:1.15;overflow-wrap:anywhere}.kpi small,dt{color:#9ba5ba;font-size:12px}.warnings{border-color:#fbbf2438;color:#ffd69c;font-size:13px;line-height:1.8}.warnings h3,.meter{display:flex;align-items:center;gap:9px}.meter progress{width:90px;accent-color:#ab90ff;height:8px}h3{font-weight:600}.blank{margin:auto;padding:50px 0}.grid2 section{min-width:0}td,th{white-space:nowrap}dd{margin-top:5px;font-weight:550}
</style>
