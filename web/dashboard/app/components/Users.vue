<script setup lang="ts">
import { api } from '../api'

const props = defineProps<{ role: string }>()
const admin = computed(() => ['admin', 'owner'].includes(props.role))
const moderate = computed(() => admin.value || props.role === 'moderator')
const labels = { rpm: 'Запросов в минуту', rpd: 'Запросов в сутки', daily_tokens: 'Токенов в сутки', monthly_tokens: 'Токенов в месяц' }
type Limits = Record<keyof typeof labels, number>
type Account = Limits & {
  id: string; name: string; email: string; telegram_id?: number; created_at: string
  rank: string; effective_rank: string; premium_until: string | null; suspended: boolean; protected: boolean
  sessions_revoked_at: string | null; service?: boolean
}
type Profile = Account & {
  requests: number; requests_today: number; tokens: number; tokens_today: number; tokens_month: number
  client_keys: number; contributions: number; last_request: string | null
  character: { name: string; class: string } | null; hero_level: number
  notes: { id: number; author: number; created_at: string; body: string }[]
}
type Agent = { conversations: number; turns: number; files: number; bytes: number }
const agent = ref<Agent>()
const agentPending = ref(false)
const people = ref<Account[]>([])
const profile = ref<Profile>()
const search = ref('')
const query = ref('')
const offset = ref(0)
const more = ref(false)
const busy = ref(false)
const error = ref('')
const message = ref('')
const creating = ref(false)
const person = reactive({ name: '', email: '', service: false })
const appKeyName = ref('')
const appKey = ref('')
const appKeyCopied = ref(false)
const policy = reactive<Limits>({ rpm: 0, rpd: 0, daily_tokens: 0, monthly_tokens: 0 })
const rank = ref('user')
const expiry = ref('')
const note = ref('')
const date = (v: string | null) => v ? new Date(v).toLocaleString('ru-RU', { dateStyle: 'medium', timeStyle: 'short' }) : '—'
const num = (v: number) => v.toLocaleString('ru-RU')
const name = (a: Account) => a.name || a.email || `Telegram ${a.telegram_id}`
const rankName = (a: Account) => a.effective_rank === 'premium' ? 'Премиум' : a.effective_rank === 'admin' ? 'Администратор' : 'Пользователь'
function localTime(v: Date) {
  return new Date(v.getTime() - v.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
function days(n: number) {
  const d = new Date()
  d.setDate(d.getDate() + n)
  expiry.value = localTime(d)
}
async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = message.value = ''
  try { await action() }
  catch (e) { error.value = e instanceof Error ? e.message : String(e) }
  finally { busy.value = false }
}
async function list(start = 0, q = search.value.trim()) {
  const result = await api<{ items: Account[]; more: boolean }>(`/accounts?q=${encodeURIComponent(q)}&offset=${start}`)
  people.value = result.items
  more.value = result.more
  offset.value = start
  query.value = q
  profile.value = undefined
  creating.value = false
}
async function loadAgent(id: string) {
  agentPending.value = true
  try {
    const data = await api<Agent>(`/agent/users/${id}`)
    if (profile.value?.id === id) agent.value = data
  } catch {
    if (profile.value?.id === id) agent.value = undefined
  } finally {
    if (profile.value?.id === id) agentPending.value = false
  }
}
async function open(id: string) {
  const a = await api<Profile>(`/accounts/${id}`)
  profile.value = a
  creating.value = false
  note.value = ''
  agent.value = undefined
  if (admin.value) void loadAgent(id)
  policy.rpm = a.rpm
  policy.rpd = a.rpd
  policy.daily_tokens = a.daily_tokens
  policy.monthly_tokens = a.monthly_tokens
  rank.value = a.rank === 'user' && a.effective_rank === 'premium' ? 'temporary' : a.rank
  expiry.value = rank.value === 'temporary' && a.premium_until ? localTime(new Date(a.premium_until)) : ''
  window.scrollTo(0, 0)
}
function create() {
  run(async () => {
    const a = await api<Account>('/users', 'POST', { name: person.name, email: person.email, service: person.service })
    person.email = person.name = search.value = query.value = ''
    person.service = false
    offset.value = 0
    creating.value = false
    appKey.value = ''
    await open(a.id)
    message.value = a.service ? 'Служебный пользователь создан' : 'Пользователь создан'
  })
}
async function issueAppKey() {
  const a = profile.value
  if (!a) return
  run(async () => {
    const created = await api<{ key: string }>(`/users/${a.id}/client-keys`, 'POST', { name: appKeyName.value.trim() || 'app' })
    appKey.value = created.key
    appKeyCopied.value = false
    appKeyName.value = ''
    message.value = 'Ключ приложения создан — сохраните его сейчас'
  })
}
async function copyAppKey() {
  try {
    await navigator.clipboard.writeText(appKey.value)
    appKeyCopied.value = true
  } catch {
    error.value = 'Не удалось скопировать ключ'
  }
}
function change(action: string, success: string, body?: unknown) {
  const a = profile.value
  if (!a) return
  run(async () => {
    await api(`/accounts/${a.id}/${action}`, action === 'policy' ? 'PUT' : 'POST', body)
    if (action === 'notes') note.value = ''
    const updated = await api<Profile>(`/accounts/${a.id}`)
    profile.value = updated
    message.value = success
  })
}
function save() {
  const until = rank.value === 'temporary' ? new Date(expiry.value) : null
  if (until && !(until.getTime() > Date.now())) {
    error.value = 'Выберите дату в будущем.'
    return
  }
  change('policy', 'Ранг и лимиты сохранены', { ...policy, rank: rank.value === 'premium' ? 'premium' : 'user', premium_until: until?.toISOString() ?? null })
}
function suspend(a: Account) {
  if (confirm(a.suspended ? `Восстановить доступ для ${name(a)}?` : `Заблокировать ${name(a)}? Сеансы будут завершены, доступ в приложение, чат и API закрыт.`)) {
    change('suspension', a.suspended ? 'Доступ восстановлен' : 'Доступ заблокирован', { suspended: !a.suspended })
  }
}
function revoke(a: Account) {
  if (confirm(`Завершить все сеансы ${name(a)}? Для входа потребуется новая авторизация Telegram. API-ключи останутся действующими.`)) {
    change('revoke', 'Сеансы завершены')
  }
}
onMounted(() => run(() => list()))
</script>

<template>
  <div class="stack accounts">
    <template v-if="!profile">
      <form class="row" @submit.prevent="run(() => list())">
        <input v-model="search" class="search" type="search" aria-label="Поиск пользователей" placeholder="Имя, почта, Telegram ID или UUID">
        <UButton type="submit" variant="soft" :loading="busy">Найти</UButton>
        <UButton v-if="admin" :disabled="busy" @click="creating = !creating">{{ creating ? 'Отмена' : 'Создать пользователя' }}</UButton>
      </form>
      <form v-if="creating" class="panel stack" @submit.prevent="create">
        <h2>Новый пользователь</h2>
        <label class="check"><input v-model="person.service" type="checkbox"> Служебный пользователь (для приложений, без Telegram)</label>
        <div class="grid2">
          <label>Имя<input v-model.trim="person.name" required maxlength="100" :placeholder="person.service ? 'Например, community-bot' : ''"></label>
          <label>Электронная почта<input v-model.trim="person.email" type="email" :required="!person.service" :placeholder="person.service ? 'Необязательно' : ''"></label>
        </div>
        <small v-if="person.service">Вход только по API-ключам: Telegram не привязан, сессий нет. Ключ можно выдать сразу после создания в карточке пользователя.</small>
        <div><UButton type="submit" :loading="busy">Создать</UButton></div>
      </form>
      <div class="panel scroll">
        <table>
          <thead><tr><th>Пользователь</th><th>Telegram ID</th><th>Ранг</th><th>Доступ</th><th>Регистрация</th></tr></thead>
          <tbody>
            <tr v-for="a in people" :key="a.id" @click="run(() => open(a.id))">
              <td><button class="person" :disabled="busy" @click.stop="run(() => open(a.id))">{{ name(a) }}</button><small>{{ a.email || a.id }}</small><UBadge v-if="a.service" variant="soft" size="sm">Служебный</UBadge></td>
              <td>{{ a.telegram_id || '—' }}</td>
              <td>{{ rankName(a) }}<small v-if="a.rank === 'user' && a.effective_rank === 'premium'">до {{ date(a.premium_until) }}</small></td>
              <td><UBadge variant="soft" :color="a.suspended ? 'error' : 'success'">{{ a.suspended ? 'Заблокирован' : 'Активен' }}</UBadge></td>
              <td>{{ date(a.created_at) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-if="!people.length && !busy && !error" class="muted empty">Пользователи не найдены</p>
      </div>
      <div v-if="offset || more" class="row between">
        <UButton variant="soft" :disabled="busy || !offset" @click="run(() => list(offset - 25, query))">Назад</UButton>
        <span class="muted">Страница {{ offset / 25 + 1 }}</span>
        <UButton variant="soft" :disabled="busy || !more" @click="run(() => list(offset + 25, query))">Далее</UButton>
      </div>
    </template>
    <template v-else>
      <div class="row between">
        <UButton variant="ghost" :disabled="busy" @click="run(() => list(offset, query))">К списку пользователей</UButton>
        <span v-if="profile.protected" class="muted">Защищённая учётная запись</span>
      </div>
      <section class="panel stack">
        <div class="row">
          <h2>{{ name(profile) }}</h2>
          <UBadge variant="soft">{{ rankName(profile) }}</UBadge>
          <UBadge v-if="profile.service" variant="soft" color="info">Служебный</UBadge>
          <UBadge variant="soft" :color="profile.suspended ? 'error' : 'success'">{{ profile.suspended ? 'Заблокирован' : 'Активен' }}</UBadge>
          <span v-if="profile.premium_until" class="muted">Премиум до {{ date(profile.premium_until) }}</span>
        </div>
        <div class="facts">
          <div><small>Идентификатор</small>{{ profile.id }}</div>
          <div><small>Почта</small>{{ profile.email || '—' }}</div>
          <div><small>Telegram ID</small>{{ profile.telegram_id || '—' }}</div>
          <div><small>Регистрация</small>{{ date(profile.created_at) }}</div>
          <div><small>Последний запрос</small>{{ date(profile.last_request) }}</div>
          <div><small>Сеансы отозваны</small>{{ date(profile.sessions_revoked_at) }}</div>
        </div>
        <div v-if="moderate && !profile.protected" class="row">
          <UButton v-if="profile.telegram_id && !profile.suspended" variant="outline" color="neutral" :disabled="busy" @click="revoke(profile)">Завершить сеансы</UButton>
          <UButton :color="profile.suspended ? 'success' : 'error'" variant="soft" :disabled="busy" @click="suspend(profile)">{{ profile.suspended ? 'Разблокировать' : 'Заблокировать' }}</UButton>
        </div>
      </section>
      <section v-if="profile.service && role === 'owner'" class="panel stack">
        <h2>API-ключ приложения</h2>
        <p class="muted">Служебный пользователь не входит через Telegram — приложение работает по клиентскому ключу.</p>
        <form v-if="!appKey" class="row" @submit.prevent="issueAppKey">
          <input v-model.trim="appKeyName" maxlength="100" placeholder="Название ключа, например production" aria-label="Название ключа приложения">
          <UButton type="submit" :loading="busy">Выдать ключ</UButton>
        </form>
        <template v-else>
          <strong>Сохраните ключ сейчас. Повторно показать его нельзя.</strong>
          <div class="row">
            <input readonly :value="appKey" aria-label="Ключ приложения" autocomplete="off">
            <UButton @click="copyAppKey">{{ appKeyCopied ? 'Скопировано' : 'Копировать' }}</UButton>
            <UButton variant="soft" @click="appKey = ''">Скрыть</UButton>
          </div>
        </template>
      </section>
      <section class="panel stack">
        <h2>Активность</h2>
        <div class="facts">
          <div><small>Запросы · сегодня / всего</small>{{ num(profile.requests_today) }} / {{ num(profile.requests) }}</div>
          <div><small>Токены · сегодня / месяц</small>{{ num(profile.tokens_today) }} / {{ num(profile.tokens_month) }}</div>
          <div><small>Всего токенов</small>{{ num(profile.tokens) }}</div>
          <div><small>Ключи · личные / в пуле</small>{{ profile.client_keys }} / {{ profile.contributions }}</div>
          <div><small>Персонаж · уровень {{ profile.hero_level }}</small>{{ profile.character ? `${profile.character.name} · ${profile.character.class}` : 'Не создан' }}</div>
          <template v-if="admin && agent">
            <div><small>Диалоги / ходы</small>{{ num(agent.conversations) }} / {{ num(agent.turns) }}</div>
            <div><small>Файлы / объём</small>{{ num(agent.files) }} / {{ num(agent.bytes) }} Б</div>
          </template>
          <small v-else-if="admin">{{ agentPending ? 'Загрузка статистики чата…' : 'Статистика чата недоступна' }}</small>
        </div>
      </section>
      <div class="grid2 cards">
        <form class="panel stack" @submit.prevent="save">
          <h2>Ранг и лимиты</h2>
          <fieldset class="stack" :disabled="busy || !admin || profile.protected">
            <label>Ранг приложения<select v-model="rank">
              <option value="user">Пользователь</option><option value="temporary">Временный премиум</option><option value="premium">Постоянный премиум</option>
              <option v-if="profile.rank === 'admin'" value="admin" disabled>Администратор</option>
            </select></label>
            <template v-if="rank === 'temporary'">
              <label>Дата окончания · местное время<input v-model="expiry" type="datetime-local" required></label>
              <div class="row"><UButton v-for="n in [7, 30, 90]" :key="n" type="button" size="xs" variant="soft" @click="days(n)">На {{ n }} дней</UButton></div>
            </template>
            <div class="grid2">
              <label v-for="(text, key) in labels" :key="key">{{ text }}<input v-model.number="policy[key]" type="number" min="0" :max="key === 'rpm' || key === 'rpd' ? 2147483647 : 9007199254740991" required></label>
            </div>
            <small>Лимиты общие для чата и всех API-ключей, включая премиум. Периоды по UTC. Ноль отключает выбранный лимит. Ранг не даёт прав сотрудника.</small>
            <div v-if="admin && !profile.protected"><UButton type="submit" :loading="busy">Сохранить</UButton></div>
          </fieldset>
        </form>
        <section class="panel stack">
          <h2>Заметки сотрудников</h2>
          <form class="stack" @submit.prevent="change('notes', 'Заметка добавлена', { body: note.trim() })">
            <textarea v-model="note" aria-label="Заметка" maxlength="2000" rows="3" required :disabled="busy" placeholder="Видно только сотрудникам. Не указывайте пароли и ключи." />
            <div><UButton type="submit" variant="soft" :disabled="busy || !note.trim()">Добавить заметку</UButton></div>
          </form>
          <small v-if="!profile.notes.length">Заметок пока нет</small>
          <div class="stack notes">
            <article v-for="n in profile.notes" :key="n.id"><small>{{ n.author || 'Владелец' }} · {{ date(n.created_at) }}</small><p>{{ n.body }}</p></article>
          </div>
        </section>
      </div>
    </template>
    <p v-if="error || message" class="feedback panel" :class="{ danger: error }" :role="error ? 'alert' : 'status'">{{ error || message }}</p>
  </div>
</template>

<style scoped>
.accounts { overflow-wrap: anywhere; }
.search { flex: 1 1 280px; }
.person { color: var(--accent); text-align: left; font-weight: 550; }
.person:hover { text-decoration: underline; }
tbody tr { cursor: pointer; }
td { min-width: 115px; }
td:first-child { min-width: 200px; }
small { display: block; }
.empty { padding: 28px 8px; text-align: center; }
.facts { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,205px),1fr)); gap: 18px; }
.facts small, article small { margin-bottom: 5px; }
.cards { align-items: start; }
.notes { max-height: 360px; overflow: auto; }
.check { flex-direction: row; align-items: center; gap: 8px; }
.check input { width: auto; }
article { border-top: 1px solid var(--line); padding-top: 12px; }
article p { white-space: pre-wrap; }
.feedback { position: sticky; bottom: 14px; padding: 12px 16px; border-color: currentColor; }
@media (max-width: 1170px) { .cards { grid-template-columns: minmax(0, 1fr); } }
</style>
