<script setup lang="ts">
import { api } from '../api'
interface Event { id:number; telegram_id:number; role:string; created_at:string; method:string; path:string; status:number }
const events = ref<Event[]>([]), query = ref(''), errors = ref(false), failure = ref('')
const rows = computed(() => events.value.filter(e => (!errors.value || e.status >= 400) && `${e.telegram_id} ${e.role} ${e.method} ${e.path} ${e.status}`.toLowerCase().includes(query.value.toLowerCase().trim())))
onMounted(async () => {
  try { events.value = await api<Event[]>('/audit?limit=100') }
  catch(e) { failure.value = (e as Error).message }
})
</script>
<template>
  <div class="panel stack">
    <div class="row between"><h2>Последние 100 действий</h2><input v-model="query" type="search" placeholder="ID, роль, маршрут, код" aria-label="Поиск в аудите"><UCheckbox v-model="errors" label="Только ошибки" /></div>
    <p class="muted">Изменения, экспорт и отказы в доступе. Тела запросов и токены не записываются.</p>
    <p v-if="failure" class="danger">{{ failure }}</p>
    <div v-else class="scroll"><table><thead><tr><th>Время</th><th>Сотрудник</th><th>Действие</th><th>Ответ</th></tr></thead>
      <tbody><tr v-for="e in rows" :key="e.id"><td>{{ new Date(e.created_at).toLocaleString('ru') }}</td><td>{{ e.telegram_id || 'Токен' }} · {{ e.role }}</td><td><code>{{ e.method }} {{ e.path }}</code></td><td><UBadge :color="e.status >= 400 ? 'error' : 'success'" variant="subtle">{{ e.status }}</UBadge></td></tr></tbody>
    </table><p v-if="!rows.length" class="muted mt-4">Нет подходящих событий.</p></div>
  </div>
</template>
