<script lang="ts">
import { defineComponent, h, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType } from 'vue'
import { init, use, type ECharts, type EChartsCoreOption } from 'echarts/core'
import { BarChart, LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { api } from '../api'

use([LineChart, BarChart, GridComponent, TooltipComponent, LegendComponent, CanvasRenderer])
interface Stats {
  requests: number; errors: number; retries: number; tokens: number; users: number
  avg_ms: number | null; p50_ms: number | null; p95_ms: number | null; p99_ms: number | null
  ttft_ms: number | null; tps: number | null
}
type Bucket = Stats & { at: string; registrations: number }
type Group = Stats & { name: string; id: string; providers?: string[]; last_seen?: string; limited: number; cost_usd: number | null; input_tokens: number; output_tokens: number; measured_requests: number }
interface Price { model: string; input_usd: number; output_usd: number }
interface Pool {
  id: string; name: string; enabled: boolean; active: number; cooling: number; invalid: number; disabled: number
  capacity: number; unknown_capacity: number; used_today: number; forecast_24h: number; seconds_left: number | null
}
interface Report {
  hours: number; summary: Stats & { retried: number; recovered: number }; timeline: Bucket[]
  users: { total: number; online: number; dau: number; wau: number; mau: number; registrations: number; d1: number | null; d7: number | null; d30: number | null }
  models: Group[]; providers: Group[]; channels: Group[]; ranks: Group[]; statuses: Group[]; pool: Pool[]
  contributors: Group[]; suspicious: Group[]
  prices: Price[]
  keys: { added: number; deleted: number; lifetime_days: number | null; converted: number }
  economics: {
    input_tokens: number; output_tokens: number; measured_requests: number
    cost_usd: number | null; priced_requests: number; priced_tokens: number
    reset_seconds: number; capacity: number; unknown_capacity: number; personal: number
    spent: number; personal_used: number; premium_today: number
  }
}
const decimal = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 2 })
export const num = (n?: number | null, unit = '') => n == null ? '—' : decimal.format(n) + unit
export const ratio = (value: number, total: number) => total ? num(100 * value / total, ' %') : '—'
export function useReport() {
  const data = shallowRef<Report>()
  const pending = ref(false)
  const error = ref('')
  const hours = ref(24)
  const updated = ref('')
  let revision = 0
  async function refresh() {
    const request = ++revision
    pending.value = true
    error.value = ''
    try {
      const report = await api<Report>(`/analytics?hours=${hours.value}`)
      if (request !== revision) return
      data.value = report
      updated.value = new Date().toLocaleTimeString('ru-RU')
    } catch (e) {
      if (request === revision) error.value = String(e)
    } finally {
      if (request === revision) pending.value = false
    }
  }
  watch(hours, () => { data.value = undefined; void refresh() })
  onMounted(refresh)
  return { data, hours, pending, error, refresh, updated }
}

const captions = { requests: 'Запросы', errors: 'Ошибки', retries: 'Повторы', tokens: 'Токены', users: 'Пользователи', registrations: 'Регистрации', p50_ms: 'p50, мс', p95_ms: 'p95, мс', p99_ms: 'p99, мс', ttft_ms: 'Первый токен, мс', tps: 'Токенов/с', avg_ms: 'Среднее, мс' }
type Metric = keyof typeof captions
const colors = ['#aa91ff', '#57cfbd', '#eab567', '#80bfff']
const compact = new Intl.NumberFormat('ru-RU', { notation: 'compact', maximumFractionDigits: 1 })
export const MetricChart = defineComponent({
  props: {
    rows: { type: Array as PropType<(Bucket | Group)[]>, required: true },
    metrics: { type: Array as PropType<Metric[]>, required: true },
    bars: Boolean,
    title: { type: String, required: true }
  },
  setup(props) {
    const element = ref<HTMLDivElement>()
    let chart: ECharts | undefined
    let observer: ResizeObserver | undefined
    function draw() {
      if (!chart) return
      const dates = new Intl.DateTimeFormat('ru-RU', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' })
      const labels = props.rows.map(r => 'at' in r ? dates.format(new Date(r.at)) : r.name || r.id || 'Без названия')
      const option: EChartsCoreOption = {
        animation: false,
        grid: { top: 46, left: 10, right: 12, bottom: 8, containLabel: true },
        legend: { top: 0, left: 0, textStyle: { color: '#b3bace' }, icon: 'circle', itemWidth: 9, itemHeight: 9 },
        tooltip: { trigger: 'axis', confine: true, renderMode: 'richText', backgroundColor: '#171a24', borderColor: '#373a49', textStyle: { color: '#ececf7' } },
        xAxis: { type: 'category', data: labels, boundaryGap: props.bars, axisTick: { show: false }, axisLine: { lineStyle: { color: '#363946' } }, axisLabel: { color: '#9099b0', hideOverlap: true, width: 120, overflow: 'truncate' } },
        yAxis: { type: 'value', splitNumber: 4, splitLine: { lineStyle: { color: '#ffffff10' } }, axisLabel: { color: '#9099b0', formatter: (v: number) => compact.format(v) } },
        series: props.metrics.map((key, index) => ({
          name: captions[key], type: props.bars ? 'bar' : 'line', showSymbol: false, symbolSize: 5,
          color: key === 'errors' ? '#fa8198' : colors[index], barMaxWidth: 32,
          itemStyle: props.bars ? { borderRadius: [4, 4, 0, 0] } : undefined,
          areaStyle: !props.bars && index === 0 ? { opacity: 0.1 } : undefined,
          data: props.rows.map(row => key === 'registrations' ? ('registrations' in row ? row.registrations : null) : row[key])
        }))
      }
      chart.setOption(option, { notMerge: true })
    }
    onMounted(() => {
      chart = init(element.value!, undefined, { renderer: 'canvas', locale: 'EN' })
      observer = new ResizeObserver(() => chart?.resize())
      observer.observe(element.value!)
      draw()
    })
    watch(() => [props.rows, props.metrics, props.bars], draw)
    onBeforeUnmount(() => { observer?.disconnect(); chart?.dispose(); chart = undefined })
    return () => h('div', { ref: element, role: 'img', 'aria-label': props.title, style: { height: '255px', minWidth: 0, width: '100%' } })
  }
})
</script>

<script setup lang="ts">
const props = defineProps<{ role: string }>()
const canPrice = computed(() => ['admin', 'owner'].includes(props.role))
const dollars = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'USD', maximumFractionDigits: 10 })
const usd = (n: number | null) => n == null ? '—' : dollars.format(n)
const duration = (seconds: number) => `${Math.floor(seconds / 3600)} ч ${Math.floor(seconds % 3600 / 60)} мин`
const { data, hours, pending, error, refresh, updated } = useReport()
const periods = { 1: 'Час', 6: '6 часов', 24: 'Сутки', 168: '7 дней', 720: '30 дней', 2160: '90 дней' }
const sections = { traffic: 'Трафик', audience: 'Аудитория', models: 'Модели и токены', latency: 'Скорость', errors: 'Ошибки', pool: 'Пул и вклад', economy: 'Экономика' }
type Section = keyof typeof sections
const section = ref<Section>('traffic')
const chartMetrics: Record<Section, Metric[]> = {
  traffic: ['requests', 'errors'], audience: ['users', 'registrations'], models: ['tokens'],
  latency: ['p50_ms', 'p95_ms', 'p99_ms'], errors: ['errors', 'retries'], pool: ['tokens'], economy: ['tokens']
}
const order = ref<'requests' | 'tokens' | 'errors' | 'p95_ms'>('requests')
const query = ref('')
const prices = computed(() => new Map(data.value?.prices.map(p => [p.model, p] as const)))
const model = ref('')
const input = ref<number | ''>('')
const output = ref<number | ''>('')
const saving = ref(false)
const priceError = ref('')
function editPrice(name: string) {
  model.value = name
  const p = prices.value.get(name)
  input.value = p?.input_usd ?? ''
  output.value = p?.output_usd ?? ''
  priceError.value = ''
}
async function savePrice(remove = false) {
  if (saving.value || (remove && !window.confirm(`Удалить ставки для ${model.value}?`))) return
  saving.value = true
  priceError.value = ''
  try {
    await api('/pricing', remove ? 'DELETE' : 'PUT', remove ? { model: model.value } :
      { model: model.value, input_usd: input.value, output_usd: output.value })
    editPrice('')
    await refresh()
  } catch (e) {
    priceError.value = String(e)
  } finally {
    saving.value = false
  }
}
const budgets = computed(() => {
  const e = data.value?.economics
  if (!e) return []
  return [
    { name: 'Личные доли', limit: e.personal, used: e.personal_used },
    { name: 'Общий пул', limit: e.capacity - e.personal, used: e.spent - e.personal_used },
    { name: 'Всего', limit: e.capacity, used: e.spent }
  ]
})
const cards = computed(() => {
  const r = data.value
  if (!r) return {}
  const { summary: s, users: u, economics: e } = r
  switch (section.value) {
    case 'traffic': return { 'Запросы': num(s.requests), 'В секунду': num(s.requests / r.hours / 3600, ' RPS'), 'В минуту': num(s.requests / r.hours / 60, ' RPM'), 'Успешность': ratio(s.requests - s.errors, s.requests), 'Токенов в час': num(s.tokens / r.hours), 'Повторные попытки': num(s.retries) }
    case 'audience': return { 'Всего': num(u.total), 'Активны за 5 минут': num(u.online), 'За период': num(s.users), 'Регистрации': num(u.registrations), 'DAU': num(u.dau), 'WAU': num(u.wau), 'MAU': num(u.mau), 'Запросов на активного': num(s.users ? s.requests / s.users : null), 'Возврат D1': num(u.d1, ' %'), 'Возврат D7': num(u.d7, ' %'), 'Возврат D30': num(u.d30, ' %') }
    case 'models': return { 'Токены': num(s.tokens), 'Вход': num(e.input_tokens), 'Выход': num(e.output_tokens), 'Средний вход': num(e.measured_requests ? e.input_tokens / e.measured_requests : null), 'Токенов в минуту': num(s.tokens / r.hours / 60), 'Без учёта токенов': ratio(s.requests - e.measured_requests, s.requests) }
    case 'latency': return { 'Среднее': num(s.avg_ms, ' мс'), 'Медиана': num(s.p50_ms, ' мс'), 'p95': num(s.p95_ms, ' мс'), 'p99': num(s.p99_ms, ' мс'), 'Первый токен': num(s.ttft_ms, ' мс'), 'Генерация': num(s.tps, ' ток/с') }
    case 'errors': return { 'Ошибки': num(s.errors), 'Доля ошибок': ratio(s.errors, s.requests), 'Повторы': num(s.retries), 'Запросы с повторами': num(s.retried), 'Успешны после повтора': num(s.recovered), 'Успешность повторов': ratio(s.recovered, s.retried), 'Ограничения HTTP 429': num(r.statuses?.find(g => g.name === '429')?.requests ?? 0) }
    case 'economy': return {
      'Оценка по тарифам': usd(e.cost_usd), 'Оценено запросов': num(e.priced_requests),
      'Покрытие запросов': ratio(e.priced_requests, s.requests), 'Покрытие токенов': ratio(e.priced_tokens, s.tokens),
      'Запросы без измерений': num(s.requests - e.measured_requests), 'Измерены без тарифа': num(e.measured_requests - e.priced_requests),
      'Токены Premium': num(r.ranks.find(g => g.name === 'premium')?.tokens ?? 0),
      'Premium сегодня, токены': num(e.premium_today)
    }
    case 'pool': {
      const active = r.pool?.filter(p => p.enabled) ?? []
      const sum = (field: 'capacity' | 'unknown_capacity' | 'used_today' | 'forecast_24h') => active.reduce((n, p) => n + p[field], 0)
      return { 'Известная ёмкость / день': num(sum('capacity')), 'Расход сегодня': num(sum('used_today')), 'Остаток': sum('unknown_capacity') ? '—' : num(active.reduce((n,p) => n + Math.max(0, p.capacity - p.used_today), 0)), 'Прогноз на 24 ч': num(sum('forecast_24h')), 'Ключей без лимита в данных': num(sum('unknown_capacity')), 'Доля топ-3 в расходе': ratio(r.contributors?.slice(0, 3).reduce((n,g) => n + g.tokens, 0) ?? 0, s.tokens) }
    }
  }
})
const tables = computed(() => {
  const r = data.value
  if (!r) return []
  const result: { label: string; rows: Group[] }[] = []
  function add(label: string, rows: Group[]) { result.push({ label, rows: rows ?? [] }) }
  switch (section.value) {
    case 'traffic': add('Каналы', r.channels); add('Провайдеры', r.providers); break
    case 'audience': add('Активность по рангам', r.ranks); break
    case 'latency': add('Провайдеры', r.providers); add('Модели', r.models); break
    case 'models': {
      const term = query.value.toLowerCase()
      const rows = r.models?.filter(g => !term || g.name.toLowerCase().includes(term)) ?? []
      add('Модели', rows.sort((a,b) => (b[order.value] ?? -1) - (a[order.value] ?? -1)))
      add('Каналы', r.channels)
      break
    }
    case 'errors': add('Ответы HTTP', r.statuses); add('Аномальная активность', r.suspicious); add('Провайдеры', r.providers); break
    case 'pool': add('Вклад владельцев ключей', r.contributors); add('Потребление по рангам', r.ranks); break
  }
  return result
})
</script>

<template>
  <div class="stack reports">
    <div class="row">
      <div class="row periods" aria-label="Период отчёта">
        <UButton v-for="(label, value) in periods" :key="value" :variant="hours === Number(value) ? 'soft' : 'ghost'" :color="hours === Number(value) ? 'primary' : 'neutral'" :aria-pressed="hours === Number(value)" @click="hours = Number(value)">{{ label }}</UButton>
      </div>
      <UButton color="neutral" variant="outline" icon="i-lucide-refresh-cw" :loading="pending" @click="refresh">Обновить</UButton>
      <small v-if="data" class="muted">На {{ updated }} · Время местное</small>
    </div>
    <nav class="row sections" aria-label="Раздел аналитики">
      <UButton v-for="(label, key) in sections" :key="key" :variant="section === key ? 'solid' : 'ghost'" :color="section === key ? 'primary' : 'neutral'" :aria-pressed="section === key" @click="section = key">{{ label }}</UButton>
    </nav>
    <p v-if="error" role="alert" class="danger">{{ error }}</p>
    <USkeleton v-if="pending && !data" class="h-72 w-full" />
    <template v-if="data">
      <div class="figures">
        <div v-for="(value, label) in cards" :key="label" class="panel figure"><small class="muted">{{ label }}</small><strong>{{ value }}</strong></div>
      </div>
      <section class="panel stack">
        <h3>{{ section === 'pool' ? 'Потребление токенов' : sections[section] }} · динамика</h3>
        <MetricChart v-if="data.timeline?.length" :rows="data.timeline" :metrics="chartMetrics[section]" :title="sections[section]" />
        <p v-else class="muted">Нет данных за период</p>
      </section>
      <div v-if="section === 'latency' && data.timeline?.length" class="grid2">
        <section v-for="key in (['ttft_ms', 'tps'] as const)" :key="key" class="panel stack">
          <h3>{{ captions[key] }}</h3>
          <MetricChart v-if="data.timeline.some(row => row[key] != null)" :rows="data.timeline" :metrics="[key]" :title="captions[key]" />
          <p v-else class="muted">Нет измерений</p>
        </section>
      </div>
      <section v-if="section === 'economy'" class="panel stack">
        <h3>Публичные тарифы · USD за миллион токенов</h3>
        <small class="muted">Оценка, не счёт. Текущие ставки применяются ко всему периоду при точном совпадении модели и наличии входных и суммарных токенов. Выход — разница между ними. Нулевая ставка означает бесплатное использование.</small>
        <form v-if="canPrice" @submit.prevent="savePrice()">
          <fieldset class="row" :disabled="saving">
            <label>Модель<input v-model.trim="model" required list="priced-models" placeholder="Имя модели" @change="editPrice(model)"></label>
            <datalist id="priced-models"><option v-for="g in data.models" :key="g.name" :value="g.name" /></datalist>
            <label>Вход<input v-model.number="input" required type="number" min="0" max="1000000000" step="any"></label>
            <label>Выход<input v-model.number="output" required type="number" min="0" max="1000000000" step="any"></label>
            <UButton type="submit" :loading="saving">{{ prices.has(model) ? 'Обновить тариф' : 'Добавить тариф' }}</UButton>
            <UButton v-if="prices.has(model)" type="button" color="error" variant="ghost" @click="savePrice(true)">Удалить</UButton>
          </fieldset>
        </form>
        <p v-if="priceError" role="alert" class="danger">{{ priceError }}</p>
        <div class="scroll"><table>
          <thead><tr><th>Модель</th><th>Тариф входа</th><th>Тариф выхода</th><th>Вход</th><th>Выход</th><th>Измерено / запросов</th><th>Оценка</th></tr></thead>
          <tbody><tr v-for="g in data.models" :key="g.name">
            <td><UButton v-if="canPrice" variant="link" :disabled="saving" @click="editPrice(g.name)">{{ g.name }}</UButton><template v-else>{{ g.name }}</template></td>
            <td>{{ prices.get(g.name)?.input_usd ?? 'Нет ставки' }}</td><td>{{ prices.get(g.name)?.output_usd ?? 'Нет ставки' }}</td>
            <td>{{ num(g.input_tokens) }}</td><td>{{ num(g.output_tokens) }}</td><td>{{ num(g.measured_requests) }} / {{ num(g.requests) }}</td><td>{{ usd(g.cost_usd) }}</td>
          </tr></tbody>
        </table></div>
        <small class="muted">До 500 моделей по запросам. Итоги включают все модели.</small>
        <details v-if="data.prices.length"><summary>Все тарифы ({{ data.prices.length }})</summary>
          <div class="scroll"><table><thead><tr><th>Модель</th><th>Вход</th><th>Выход</th></tr></thead>
            <tbody><tr v-for="p in data.prices" :key="p.model">
              <td><UButton v-if="canPrice" variant="link" :disabled="saving" @click="editPrice(p.model)">{{ p.model }}</UButton><template v-else>{{ p.model }}</template></td>
              <td>{{ p.input_usd }}</td><td>{{ p.output_usd }}</td>
            </tr></tbody>
          </table></div>
        </details>
      </section>
      <section v-if="section === 'pool' || section === 'economy'" class="panel stack">
        <h3>Суточный баланс · до сброса в 00:00 UTC {{ duration(data.economics.reset_seconds) }}</h3>
        <p v-if="data.economics.unknown_capacity" class="muted">Неизвестны лимиты ключей: {{ data.economics.unknown_capacity }}. Распределение и остатки не рассчитаны. Расход сегодня: {{ num(data.economics.spent) }} токенов.</p>
        <div v-else class="scroll"><table>
          <thead><tr><th>Бюджет</th><th>Ёмкость</th><th>Потрачено</th><th>Остаток</th><th>Дефицит</th></tr></thead>
          <tbody><tr v-for="b in budgets" :key="b.name">
            <td>{{ b.name }}</td><td>{{ num(b.limit) }}</td><td>{{ num(b.used) }}</td>
            <td>{{ num(Math.max(0,b.limit-b.used)) }}</td><td :class="{danger:b.used>b.limit}">{{ num(Math.max(0,b.used-b.limit)) }}</td>
          </tr></tbody>
        </table></div>
        <small class="muted">Оценка по активным ключам включённых провайдеров и текущим рангам. Обычным пользователям — 70 % вклада каждого, в общий пул — 30 % и прочая ёмкость. Из общего пула вычитается расход сверх личных долей, включая Premium, администраторов и запросы без владельца.</small>
      </section>
      <section v-if="section === 'pool'" class="panel stack">
        <h3>Вклад за период</h3>
        <div class="figures">
          <div class="figure"><small>Новые ключи</small><strong>{{ num(data.keys.added) }}</strong></div>
          <div class="figure"><small>Удалено</small><strong>{{ num(data.keys.deleted) }}</strong></div>
          <div class="figure"><small>Средний срок жизни удалённых</small><strong>{{ num(data.keys.lifetime_days, ' дн.') }}</strong></div>
          <div class="figure"><small>Внесли ключ после регистрации</small><strong>{{ num(data.keys.converted) }} / {{ num(data.users.registrations) }}</strong></div>
          <div class="figure"><small>Конверсия регистраций во вклад</small><strong>{{ ratio(data.keys.converted, data.users.registrations) }}</strong></div>
          <div class="figure"><small>Доля крупнейшего донора</small><strong>{{ ratio(data.contributors[0]?.tokens ?? 0, data.summary.tokens) }}</strong></div>
        </div>
        <small class="muted">Удаления до начала учёта не отражены. Доли доноров рассчитаны от всех токенов за период по сохранившимся ключам.</small>
        <h3>Состояние пула сейчас</h3>
        <div class="scroll"><table>
          <thead><tr><th>Провайдер</th><th>До исчерпания</th><th>Активны</th><th>Пауза</th><th>Невалидны</th><th>Отключены</th><th>Токены сегодня</th><th>Ёмкость / день</th><th>Загрузка</th><th>Остаток</th><th>Прогноз на 24 ч</th></tr></thead>
          <tbody><tr v-for="p in data.pool" :key="p.id">
            <td>{{ p.name }} <UBadge v-if="!p.enabled" color="neutral" variant="soft">Отключён</UBadge></td>
            <td :class="{ danger: p.seconds_left != null && p.seconds_left < data.economics.reset_seconds }">
              {{ p.seconds_left == null ? '—' : p.seconds_left === 0 ? 'Исчерпано' : p.seconds_left < data.economics.reset_seconds ? duration(p.seconds_left) : 'Хватит до сброса' }}
            </td>
            <td>{{ num(p.active) }}</td><td>{{ num(p.cooling) }}</td><td>{{ num(p.invalid) }}</td><td>{{ num(p.disabled) }}</td>
            <td>{{ num(p.used_today) }}</td><td>{{ num(p.capacity) }}<small v-if="p.unknown_capacity">Неизвестно: {{ p.unknown_capacity }} кл.</small></td>
            <td>{{ p.unknown_capacity ? '—' : ratio(p.used_today, p.capacity) }}</td><td>{{ p.unknown_capacity ? '—' : num(Math.max(0, p.capacity - p.used_today)) }}</td>
            <td :class="{ danger: p.enabled && !p.unknown_capacity && p.forecast_24h > p.capacity }">{{ num(p.forecast_24h) }}</td>
          </tr></tbody>
        </table></div>
        <small class="muted">Прогноз основан на среднем расходе за выбранный период. При неполных данных о лимитах остаток и загрузка не рассчитываются.</small>
      </section>
      <section v-for="table in tables" :key="table.label" class="panel stack">
        <div class="row"><h3>{{ table.label }}</h3>
          <template v-if="section === 'models' && table.label === 'Модели'">
            <input v-model.trim="query" type="search" placeholder="Поиск по модели" aria-label="Поиск по модели">
            <select v-model="order" aria-label="Сортировка"><option value="requests">По запросам</option><option value="tokens">По токенам</option><option value="errors">По ошибкам</option><option value="p95_ms">По p95</option></select>
          </template>
        </div>
        <small v-if="table.label === 'Аномальная активность'" class="muted">До 30 пользователей: не менее 5 ошибок при доле от 50 % или не менее 5 ответов HTTP 429.</small>
        <small v-if="table.label === 'Вклад владельцев ключей'" class="muted">До 30 владельцев по расходу токенов на их ключах.</small>
        <small v-if="section === 'audience'" class="muted">Возврат D1, D7 и D30 учитывает завершённые суточные окна для регистраций за последние 90 дней.</small>
        <div v-if="table.rows.length" class="scroll"><table>
          <thead><tr><th>Группа</th><th>Запросы</th><th>Пользователи</th><th>Токены</th><th>Доля токенов</th><th>Ошибки</th><th>Доля ошибок</th><th>HTTP 429</th><th>Повторы</th><th>Среднее</th><th>p50</th><th>p95</th><th>p99</th><th>Первый токен</th><th>Ток/с</th><th>Последний запрос</th></tr></thead>
          <tbody><tr v-for="g in table.rows" :key="g.id || g.name">
            <td>{{ g.name || g.id || 'Без названия' }}<small v-if="g.providers?.length">{{ g.providers.join(', ') }}</small><small v-if="g.id && g.id !== g.name">{{ g.id }}</small></td>
            <td>{{ num(g.requests) }}</td><td>{{ num(g.users) }}</td><td>{{ num(g.tokens) }}</td><td>{{ ratio(g.tokens, data.summary.tokens) }}</td>
            <td>{{ num(g.errors) }}</td><td>{{ ratio(g.errors, g.requests) }}</td><td>{{ num(g.limited) }}</td><td>{{ num(g.retries) }}</td>
            <td v-for="key in (['avg_ms','p50_ms','p95_ms','p99_ms','ttft_ms'] as const)" :key="key">{{ num(g[key], ' мс') }}</td>
            <td>{{ num(g.tps) }}</td><td>{{ g.last_seen ? new Date(g.last_seen).toLocaleString('ru-RU') : '—' }}</td>
          </tr></tbody>
        </table></div>
        <p v-else class="muted">Нет данных</p>
      </section>
    </template>
  </div>
</template>

<style scoped>
fieldset.row{align-items:flex-end}fieldset label{display:grid;gap:4px;min-width:0}fieldset input{max-width:100%;width:14rem}summary{cursor:pointer}
.reports{font-variant-numeric:tabular-nums}.periods,.sections{gap:4px}.figures{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,165px),1fr));gap:12px}.figure{display:flex;flex-direction:column;justify-content:space-between;gap:12px}.figure strong{font-size:clamp(18px,1.6vw,24px);letter-spacing:-.03em;overflow-wrap:anywhere}td,th{white-space:nowrap}td small{display:block;color:#9da5ba}section{min-width:0}h3{font-weight:600}.scroll{max-height:520px}
</style>
