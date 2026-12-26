<script setup lang="ts">
import { api } from '../api'

const props = defineProps<{ role: string }>()
interface User { id: string; email: string; name: string; rank: string }
interface Limits { rpm: number; rpd: number; daily_tokens: number; monthly_tokens: number }
interface ClientKey extends Limits {
  id: string; user_id: string; prefix: string; name: string; created_at: string; revoked_at?: string
}
interface Usage extends Limits { requests_today: number; tokens_today: number; tokens_this_month: number }
const keys = ref<ClientKey[]>([])
const users = ref(new Map<string, User>())
const search = ref('')
const status = ref('active')
const error = ref('')
const busy = ref(false)
const secret = ref('')
const copied = ref(false)
const editing = ref<ClientKey>()
const usage = ref<Usage>()
const limits = ref<Limits>({ rpm: 0, rpd: 0, daily_tokens: 0, monthly_tokens: 0 })
const labels = { rpm: 'Запросов в минуту', rpd: 'Запросов в сутки', daily_tokens: 'Токенов в сутки', monthly_tokens: 'Токенов в месяц' }
const canEdit = computed(() => ['owner', 'admin'].includes(props.role))
const visible = computed(() => keys.value.filter(k => {
  const u = users.value.get(k.user_id)
  return (!status.value || (status.value === 'revoked') === !!k.revoked_at) &&
    `${k.name} ${k.prefix} ${k.user_id} ${u?.name} ${u?.email}`.toLowerCase().includes(search.value.trim().toLowerCase())
}))
async function run(fn: () => Promise<void>) {
  busy.value = true
  error.value = ''
  try { await fn() } catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
async function load() {
  const [list, people] = await Promise.all([api<ClientKey[]>('/client-keys'), api<User[]>('/users')])
  keys.value = list
  users.value = new Map(people.map(u => [u.id, u]))
}
function open(k?: ClientKey) {
  usage.value = undefined
  limits.value = { rpm: k?.rpm ?? 0, rpd: k?.rpd ?? 0, daily_tokens: k?.daily_tokens ?? 0, monthly_tokens: k?.monthly_tokens ?? 0 }
  editing.value = k ?? { id: '', name: '', user_id: '', prefix: '', created_at: '', ...limits.value }
  if (k) run(async () => { usage.value = await api<Usage>(`/client-keys/${k.id}/usage`) })
}
function save(k: ClientKey) {
  run(async () => {
    if (k.id) await api(`/client-keys/${k.id}`, 'PATCH', limits.value)
    else {
      const created = await api<{ key: string }>(`/users/${k.user_id}/client-keys`, 'POST', { name: k.name, ...limits.value })
      secret.value = created.key
      copied.value = false
      status.value = 'active'
      search.value = ''
    }
    editing.value = undefined
    await load()
  })
}
function revoke(k: ClientKey) {
  if (!confirm(`Безвозвратно отозвать ключ ${k.prefix}…? Запросы с этим ключом перестанут работать.`)) return
  run(async () => {
    await api(`/client-keys/${k.id}`, 'DELETE')
    editing.value = undefined
    await load()
  })
}
function copy() {
  run(async () => { await navigator.clipboard.writeText(secret.value); copied.value = true })
}
function quota(used: number, limit: number) {
  return `${used.toLocaleString('ru-RU')} / ${limit ? limit.toLocaleString('ru-RU') : '∞'}`
}
onMounted(() => run(load))
</script>

<template>
  <div class="stack">
    <div class="row">
      <input v-model="search" type="search" placeholder="Пользователь, ключ, префикс" aria-label="Поиск ключа">
      <select v-model="status" aria-label="Статус ключа"><option value="active">Действующие</option><option value="revoked">Отозванные</option><option value="">Все статусы</option></select>
      <UButton :loading="busy" :disabled="!!editing" variant="soft" @click="run(load)">Обновить</UButton>
      <UButton v-if="role === 'owner' && !secret && !editing" :disabled="busy" @click="open()">Выдать ключ</UButton>
    </div>
    <p v-if="error" role="alert" class="danger">{{ error }}</p>
    <section v-if="secret" class="panel stack">
      <strong>Сохраните ключ сейчас. Повторно показать его нельзя.</strong>
      <input readonly :value="secret" aria-label="Выпущенный ключ" autocomplete="off">
      <div class="row"><UButton @click="copy">{{ copied ? 'Скопировано' : 'Копировать' }}</UButton><UButton variant="soft" @click="secret = ''">Скрыть навсегда</UButton></div>
    </section>
    <form v-if="editing" class="panel stack" @submit.prevent="save(editing)">
      <strong>{{ editing.id ? `${editing.name} · ${editing.prefix}…` : 'Выдача клиентского ключа' }}</strong>
      <div v-if="!editing.id" class="grid2">
        <label>Пользователь<select v-model="editing.user_id" required><option disabled value="">Выберите пользователя</option><option v-for="u in users.values()" :key="u.id" :value="u.id">{{ u.name }} · {{ u.email || u.id }}</option></select></label>
        <label>Название<input v-model.trim="editing.name" required placeholder="Например, рабочий проект"></label>
      </div>
      <div v-if="usage" class="row">
        <UBadge color="neutral" variant="soft">Запросы за сутки: {{ quota(usage.requests_today, usage.rpd) }}</UBadge>
        <UBadge color="neutral" variant="soft">Токены за сутки: {{ quota(usage.tokens_today, usage.daily_tokens) }}</UBadge>
        <UBadge color="neutral" variant="soft">За месяц: {{ quota(usage.tokens_this_month, usage.monthly_tokens) }}</UBadge>
      </div>
      <div v-if="canEdit && !editing.revoked_at" class="grid2">
        <label v-for="(text, field) in labels" :key="field">{{ text }}<input v-model.number="limits[field]" type="number" min="0" :max="field === 'rpm' || field === 'rpd' ? 2147483647 : 9007199254740991" required></label>
      </div>
      <p class="muted">Периоды по UTC. Ноль — без лимита ключа, для RPM — общий лимит сервиса. Для premium и admin ограничения не действуют.</p>
      <div class="row">
        <UButton v-if="canEdit && !editing.revoked_at" type="submit" :loading="busy">{{ editing.id ? 'Сохранить лимиты' : 'Выдать' }}</UButton>
        <UButton variant="ghost" :disabled="busy" @click="editing = undefined">Закрыть</UButton>
      </div>
    </form>
    <div class="panel scroll">
      <table>
        <thead><tr><th>Ключ</th><th>Пользователь</th><th>RPM / RPD</th><th>Токены · сутки / месяц</th><th>Статус</th><th>Действия</th></tr></thead>
        <tbody>
          <tr v-for="k in visible" :key="k.id">
            <td>{{ k.name }}<br><code class="muted">{{ k.prefix }}…</code></td>
            <td>{{ users.get(k.user_id)?.email || users.get(k.user_id)?.name || k.user_id }}</td>
            <td>{{ k.rpm || 'общий' }} / {{ k.rpd || '∞' }}</td>
            <td>{{ k.daily_tokens || '∞' }} / {{ k.monthly_tokens || '∞' }}</td>
            <td><UBadge :color="k.revoked_at ? 'neutral' : 'success'" variant="soft">{{ k.revoked_at ? 'Отозван' : 'Выдан' }}</UBadge><br><small>{{ new Date(k.revoked_at || k.created_at).toLocaleDateString('ru-RU') }}</small></td>
            <td><div class="row">
              <UButton size="sm" variant="soft" :disabled="busy || !!editing" @click="open(k)">Расход и лимиты</UButton>
              <UButton v-if="role !== 'support' && !k.revoked_at" color="error" size="sm" variant="ghost" :disabled="busy || !!editing" @click="revoke(k)">Отозвать</UButton>
            </div></td>
          </tr>
        </tbody>
      </table>
      <p v-if="!busy && !visible.length" class="muted">Ключи не найдены</p>
    </div>
  </div>
</template>

<style scoped>
label { display: grid; gap: .4rem; min-width: 0; }
select { max-width: 100%; }
</style>
