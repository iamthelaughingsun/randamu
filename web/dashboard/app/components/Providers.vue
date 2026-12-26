<script setup lang="ts">
import { api } from '../api'

defineProps<{ role: string }>()
interface Provider {
  id: string; name: string; kind: string; enabled: boolean; description: string
  base_url: string; path_prefix: string; default_daily_tokens: number
}
const providers = ref<Provider[]>([])
const draft = ref<Provider>()
const search = ref('')
const busy = ref(false)
const error = ref('')
const visible = computed(() => providers.value.filter(p =>
  `${p.name} ${p.kind} ${p.base_url} ${p.description}`.toLowerCase().includes(search.value.trim().toLowerCase())))

async function refresh(change?: () => Promise<unknown>) {
  busy.value = true
  error.value = ''
  try {
    if (change) {
      await change()
      draft.value = undefined
    }
    providers.value = await api<Provider[]>('/providers')
  } catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
function save(p: Provider) {
  const { base_url, path_prefix, description, default_daily_tokens } = p
  const fields = { base_url, path_prefix, description, default_daily_tokens }
  if (p.id) {
    const old = providers.value.find(v => v.id === p.id)
    if (old?.base_url !== base_url && !confirm('Все ключи провайдера будут отправляться на новый адрес. Продолжить?')) return
    return refresh(() => api(`/providers/${p.id}`, 'PATCH', fields))
  }
  return refresh(() => api('/providers', 'POST', { name: p.name, kind: p.kind, ...fields }))
}
function remove(p: Provider) {
  if (confirm(`Удалить «${p.name}» и все его ключи без возможности восстановления?`))
    refresh(() => api(`/providers/${p.id}`, 'DELETE'))
}
onMounted(() => refresh())
</script>

<template>
  <div class="stack">
    <div class="row">
      <input v-model="search" type="search" placeholder="Название, адрес или протокол" aria-label="Поиск провайдера">
      <UButton variant="soft" :loading="busy" @click="refresh()">Обновить</UButton>
      <UButton v-if="role === 'owner' && !draft" :disabled="busy" @click="draft = { id: '', name: '', kind: 'openai', enabled: true, base_url: '', path_prefix: '/v1', description: '', default_daily_tokens: 0 }">Добавить провайдера</UButton>
    </div>
    <p v-if="error" class="danger" role="alert">{{ error }}</p>
    <form v-if="draft && role === 'owner'" class="panel stack" @submit.prevent="save(draft)">
      <h3>{{ draft.id ? draft.name : 'Новый провайдер' }}</h3>
      <div class="grid2">
        <label>Название<input v-model.trim="draft.name" required :disabled="!!draft.id"></label>
        <label>Протокол<select v-model="draft.kind" :disabled="!!draft.id" @change="draft.path_prefix = draft.kind === 'openai' ? '/v1' : ''"><option value="openai">OpenAI</option><option value="gemini">Gemini</option></select></label>
        <label>Базовый URL<input v-model.trim="draft.base_url" type="url" pattern="https?://[^@?#]+" placeholder="https://api.example.com" required></label>
        <label>Префикс пути<input v-model.trim="draft.path_prefix" placeholder="/v1" pattern="[^?#]*"></label>
        <label>Токенов в сутки на ключ (0 — не задано)<input v-model.number="draft.default_daily_tokens" type="number" min="0" max="9007199254740991" required></label>
        <label>Описание<input v-model.trim="draft.description"></label>
      </div>
      <p class="muted">Указывайте только доверенный адрес без паролей и параметров. На него отправляются ключи пула.</p>
      <div class="row"><UButton type="submit" :loading="busy">Сохранить</UButton><UButton variant="ghost" :disabled="busy" @click="draft = undefined">Отмена</UButton></div>
    </form>
    <div class="grid2">
      <article v-for="p in visible" :key="p.id" class="panel stack">
        <div class="row"><strong>{{ p.name }}</strong><UBadge color="neutral" variant="subtle">{{ p.kind }}</UBadge><UBadge :color="p.enabled ? 'success' : 'neutral'" variant="soft">{{ p.enabled ? 'Включён' : 'Отключён' }}</UBadge></div>
        <code>{{ p.base_url }}{{ p.path_prefix }}</code>
        <p v-if="p.description">{{ p.description }}</p>
        <small class="muted">Токенов в сутки на ключ: {{ p.default_daily_tokens ? p.default_daily_tokens.toLocaleString('ru-RU') : 'не задано' }}</small>
        <div v-if="role === 'owner' && !draft" class="row">
          <UButton variant="soft" :disabled="busy" @click="draft = { ...p }">Изменить</UButton>
          <UButton color="neutral" variant="outline" :disabled="busy" @click="refresh(() => api(`/providers/${p.id}`, 'PATCH', { enabled: !p.enabled }))">{{ p.enabled ? 'Отключить' : 'Включить' }}</UButton>
          <UButton color="error" variant="ghost" :disabled="busy" @click="remove(p)">Удалить</UButton>
        </div>
      </article>
    </div>
    <p v-if="!busy && !visible.length" class="muted">Провайдеры не найдены</p>
  </div>
</template>

<style scoped>
label { display: grid; gap: .4rem; }
article { overflow-wrap: anywhere; min-width: 0; }
</style>
