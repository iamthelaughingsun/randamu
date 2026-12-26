<script setup lang="ts">
import { api } from '../api'

const props = defineProps<{ role: string }>()
const owner = computed(() => props.role === 'owner')
type Settings = { enabled: boolean; threshold: number; digest: boolean; digest_utc: string }
const settings = ref<Settings & { ready: boolean; recipients: number }>()
const busy = ref('')
const error = ref('')
const notice = ref('')

async function run(action: 'load' | 'save' | 'test') {
  if (busy.value) return
  busy.value = action
  notice.value = error.value = ''
  try {
    if (action === 'load') {
      settings.value = await api<Settings & { ready: boolean; recipients: number }>('/alerts')
    } else if (action === 'save' && settings.value) {
      const { enabled, threshold, digest, digest_utc } = settings.value
      const saved = await api<Settings>('/alerts', 'PUT', { enabled, threshold, digest, digest_utc })
      Object.assign(settings.value, saved)
      notice.value = 'Настройки сохранены.'
    } else if (action === 'test') {
      const result = await api<{ sent: number }>('/alerts/test', 'POST')
      notice.value = `Тестовое сообщение отправлено. Получателей: ${result.sent}.`
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Не удалось выполнить операцию.'
  } finally {
    busy.value = ''
  }
}

onMounted(() => run('load'))
</script>

<template>
  <div class="stack">
    <section class="panel stack">
      <div class="row">
        <h2>Уведомления в Telegram</h2>
        <UButton variant="outline" :loading="busy === 'load'" :disabled="!!busy" @click="run('load')">Обновить</UButton>
      </div>
      <p v-if="error" class="danger" role="alert">{{ error }}</p>
      <p v-if="notice" role="status">{{ notice }}</p>
      <template v-if="settings">
        <p v-if="!settings.ready" class="danger">Настройте токен бота и Telegram ID владельцев на сервере.</p>
        <p class="muted">Только личные чаты владельцев из конфигурации сервера. Получателей: {{ settings.recipients }}. Каждый должен запустить бота в Telegram.</p>
        <p v-if="!owner">Изменять настройки и отправлять проверочные сообщения может только владелец.</p>
        <form class="stack" @submit.prevent="run('save')">
          <fieldset class="stack" :disabled="!owner || !!busy">
            <label class="row"><input v-model="settings.enabled" type="checkbox" :disabled="!settings.ready && !settings.enabled"> Включить уведомления</label>
            <div class="grid2">
              <label class="stack">Порог остатка суточной ёмкости, %
                <input v-model.number="settings.threshold" type="number" min="1" max="100" required>
              </label>
              <label class="stack">Время ежедневной сводки (UTC)
                <input v-model="settings.digest_utc" type="time" required>
              </label>
            </div>
            <label class="row"><input v-model="settings.digest" type="checkbox"> Включить сводку за последние 24 часа</label>
            <p class="muted">При выключенных уведомлениях сводка не отправляется. Если время уже прошло, сегодняшняя сводка придёт при ближайшей проверке.</p>
          </fieldset>
          <div v-if="owner" class="row">
            <UButton type="submit" :loading="busy === 'save'" :disabled="!!busy">Сохранить</UButton>
            <UButton type="button" variant="outline" :loading="busy === 'test'" :disabled="!!busy || !settings.ready" @click="run('test')">Отправить тест всем владельцам</UButton>
          </div>
        </form>
      </template>
    </section>
    <section class="panel stack">
      <h3>Когда приходит предупреждение</h3>
      <p>Проверка каждую минуту. Повтор одного типа предупреждения — не чаще раза в час.</p>
      <p>Пул: низкий остаток известной ёмкости, недоступность провайдера, недействительные ключи.</p>
      <p>За 5 минут: от 5 ошибок 5xx при доле от 20 %, от 5 запросов с 429 провайдера или от 20 отказов шлюза для одного ключа.</p>
      <p>Нагрузка: от 100 запросов за 5 минут при росте в 4 раза относительно предыдущих 30 минут, от 100 одновременных запросов или потеря записей аудита.</p>
      <p>База данных: ошибка или тайм-аут проверки после подтверждения включённых уведомлений.</p>
    </section>
  </div>
</template>
