<script setup lang="ts">
import { api } from '../api'
const props = defineProps<{role:string}>()
interface Settings { model:string; provider:string; temperature:number; max_tokens:number; context_window:number; iterations:number; sandbox:boolean }
interface Provider { id:string; name:string; enabled:boolean; kind:string }
const data = ref<{settings:Settings; busy:number; runtimes:number}>()
const providers = ref<Provider[]>([]), pending = ref(false), error = ref('')
const toast = useToast()
onMounted(async () => {
  try { [data.value, providers.value] = await Promise.all([api<NonNullable<typeof data.value>>('/agent'), api<Provider[]>('/providers')]) }
  catch(e) { error.value = (e as Error).message }
})
async function save() {
  if (!data.value || props.role !== 'owner' || !confirm('Применить параметры ко всем новым сообщениям?')) return
  pending.value = true; error.value = ''
  try {
    data.value.settings = await api<Settings>('/agent','PUT',data.value.settings)
    toast.add({title:'Настройки применены',color:'success'})
  } catch(e) { error.value = (e as Error).message } finally { pending.value = false }
}
</script>
<template>
  <div class="stack">
    <p v-if="error" class="panel danger" role="alert">{{ error }}</p>
    <template v-if="data">
      <section class="panel row between"><h2>Сервис агента</h2><UBadge color="success" variant="subtle">Подключён</UBadge><span>Загружено профилей: {{ data.runtimes }}</span><span>В работе: {{ data.busy }}</span></section>
      <form class="panel stack" @submit.prevent="save">
        <h2>Генерация</h2>
        <fieldset :disabled="pending || role !== 'owner'" class="grid2">
          <label>Маршрут<select v-model="data.settings.provider"><option value="">Из окружения</option><option v-for="p in providers" :key="p.id" :value="p.kind==='gemini'?'gemini':p.name" :disabled="!p.enabled">{{ p.name }}</option></select></label>
          <label>Модель<input v-model.trim="data.settings.model" required maxlength="160"></label>
          <label>Лимит токенов ответа<input v-model.number="data.settings.max_tokens" type="number" min="128" max="131072" required></label>
          <label>Контекст в токенах<input v-model.number="data.settings.context_window" type="number" min="1024" max="2000000" required></label>
          <label>Температура<input v-model.number="data.settings.temperature" type="number" min="0" max="2" step="0.01" required></label>
          <label>Лимит итераций инструментов<input v-model.number="data.settings.iterations" type="number" min="1" max="60" required></label>
          <UCheckbox v-model="data.settings.sandbox" label="Песочница для генерации файлов и запуска кода"/>
        </fieldset>
        <p class="muted">Укажите идентификатор модели, доступной у выбранного провайдера. Новые параметры применяются со следующего запроса. Активные диалоги не удаляются.</p>
        <div v-if="role === 'owner'"><UButton :loading="pending" type="submit">Применить</UButton></div>
      </form>
    </template>
  </div>
</template>
