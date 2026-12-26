<script setup lang="ts">
import { api } from '../api'
interface Member { telegram_id: number; role: string; updated_at?: string; configured: boolean }
const names: Record<string, string> = { owner:'Владелец', admin:'Администратор', moderator:'Модератор', support:'Поддержка' }
const rights = [
  ['owner','Управляет командой, адресами провайдеров, агентом, импортом и экспортом ключей. Назначается через окружение.'],
  ['admin','Управляет пулом, лимитами и закрытым Premium, редактирует инструкции, объявления и прогресс героев.'],
  ['moderator','Разбирает запросы, блокирует аккаунты и отзывает пользовательские сессии и клиентские ключи.'],
  ['support','Просматривает сводку и карточки, оставляет внутренние заметки. Без доступа к секретам.'],
] as const
const members = ref<Member[]>([])
const id = ref(''), grant = ref('support'), busy = ref(false), error = ref('')
const toast = useToast()
async function refresh() {
  try { members.value = await api<Member[]>('/staff') } catch(e) { error.value = (e as Error).message }
}
async function save(remove?: Member) {
  const target = remove?.telegram_id ?? Number(id.value)
  const previous = members.value.find(m => m.telegram_id === target)
  if (!Number.isSafeInteger(target) || target <= 0 || target >= 2**52) { error.value = 'Проверьте цифровой ID Telegram.'; return }
  if (previous?.configured) { error.value = 'Владелец назначен в окружении.'; return }
  if (!confirm(remove ? `Отозвать доступ у ${target}?` : `Назначить ${target} роль «${names[grant.value]}»?`)) return
  busy.value = true; error.value = ''
  try {
    if (remove) await api(`/staff?telegram_id=${target}`, 'DELETE')
    else await api('/staff','PUT',{telegram_id:target, role:grant.value})
    id.value = ''; grant.value = 'support'
    await refresh()
    toast.add({title:remove ? 'Доступ отозван' : 'Роль сохранена',color:'success'})
  } catch(e) { error.value = (e as Error).message } finally { busy.value = false }
}
onMounted(refresh)
</script>
<template>
  <div class="stack">
    <form class="panel stack" @submit.prevent="save()">
      <h2>Доступ через Telegram</h2>
      <div class="row"><input v-model="id" required pattern="[0-9]+" inputmode="numeric" placeholder="Telegram ID" aria-label="Telegram ID">
        <select v-model="grant" aria-label="Роль"><option v-for="[key] in rights.slice(1)" :key="key" :value="key">{{ names[key] }}</option></select>
        <UButton type="submit" :loading="busy" icon="i-lucide-user-plus">Назначить роль</UButton>
      </div>
      <p class="muted">Изменение прав завершит старую сессию сотрудника. Для входа нужен настроенный бот админки. Роль не выдаёт Premium.</p>
      <p v-if="error" role="alert" class="danger">{{ error }}</p>
    </form>
    <div class="panel scroll"><table><thead><tr><th>Telegram ID</th><th>Роль</th><th>Обновлено</th><th>Действия</th></tr></thead>
      <tbody><tr v-for="m in members" :key="m.telegram_id"><td>{{ m.telegram_id }}</td><td>{{ names[m.role] }}</td><td>{{ m.updated_at ? new Date(m.updated_at).toLocaleString('ru') : 'Окружение' }}</td>
        <td><div v-if="!m.configured" class="row"><UButton variant="soft" @click="id=String(m.telegram_id);grant=m.role">Изменить</UButton><UButton :disabled="busy" color="error" variant="ghost" @click="save(m)">Отозвать</UButton></div></td>
      </tr></tbody></table><p v-if="!members.length" class="muted mt-4">Сотрудники ещё не добавлены.</p></div>
    <div class="grid2"><article v-for="[key,desc] in rights" :key="key" class="panel"><h3>{{ names[key] }}</h3><p class="muted mt-2">{{ desc }}</p></article></div>
  </div>
</template>
