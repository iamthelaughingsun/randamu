<script setup lang="ts">
import { api } from '../api'
import geminiLogin from '../../../src/app/gemini-login.png'
import groqLogin from '../../../src/app/groq-login.png'

const props = defineProps<{ role: string }>()
const editable = computed(() => ['owner', 'admin'].includes(props.role))
interface Step { text: string; image?: string }
interface Guide { id: 'gemini' | 'groq'; title: string; steps: Step[]; cost: string; troubleshooting: string }
interface Announcement { id?: string; title: string; body: string; published: boolean; updated_at?: string }
interface ContentData { guides: Guide[]; announcements: Announcement[] }
const screenshots = { gemini: geminiLogin, groq: groqLogin }
const data = ref<ContentData>()
const active = ref('gemini')
const guide = computed(() => data.value?.guides.find(g => g.id === active.value))
const announcement = ref<Announcement>()
const busy = ref(false)
const error = ref('')
const feedback = ref('')

async function run(action: () => Promise<void>, message = '') {
  busy.value = true
  error.value = feedback.value = ''
  try {
    await action()
    feedback.value = message
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Не удалось выполнить операцию.'
  } finally {
    busy.value = false
  }
}
function load() {
  return run(async () => { data.value = await api<ContentData>('/content') })
}
onMounted(load)
function switchTab(tab: string) {
  active.value = tab
  feedback.value = error.value = ''
}
function saveGuide(g: Guide) {
  return run(async () => {
    if (new Blob([JSON.stringify(g)]).size > 1048576) throw new Error('Инструкция больше 1 МБ. Уменьшите изображения.')
    await api(`/content/guides/${g.id}`, 'PUT', g)
  }, 'Инструкция опубликована.')
}
function attach(event: Event, step: Step) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  return run(async () => {
    if (file.size > 8000000 || !['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) {
      throw new Error('Выберите PNG, JPEG или WebP до 8 МБ.')
    }
    const image = await createImageBitmap(file)
    const canvas = document.createElement('canvas')
    const scale = Math.min(1, 1280 / Math.max(image.width, image.height))
    canvas.width = Math.round(image.width * scale)
    canvas.height = Math.round(image.height * scale)
    canvas.getContext('2d')!.drawImage(image, 0, 0, canvas.width, canvas.height)
    image.close()
    const url = canvas.toDataURL('image/jpeg', 0.82)
    if (url.length > 200000) throw new Error('Снимок слишком большой. Обрежьте его до нужной области.')
    step.image = url
  })
}
function edit(item?: Announcement) {
  feedback.value = error.value = ''
  announcement.value = item ? { ...item } : { title: '', body: '', published: false }
}
function saveAnnouncement(item: Announcement) {
  return run(async () => {
    const { id, title, body, published } = item
    const saved = await api<Announcement>(`/content/announcements${id ? `/${id}` : ''}`, id ? 'PUT' : 'POST', { title, body, published })
    data.value!.announcements = [saved, ...data.value!.announcements.filter(a => a.id !== saved.id)]
    announcement.value = undefined
  }, item.published ? 'Объявление опубликовано.' : 'Объявление сохранено в черновиках.')
}
function remove(item: Announcement) {
  if (!confirm(`Удалить объявление «${item.title}» без возможности восстановления?`)) return
  return run(async () => {
    await api(`/content/announcements/${item.id}`, 'DELETE')
    data.value!.announcements = data.value!.announcements.filter(a => a.id !== item.id)
    announcement.value = undefined
  }, 'Объявление удалено.')
}
</script>

<template>
  <div class="stack content-editor">
    <div class="row">
      <UButton v-for="(name, tab) in { gemini: 'Google Gemini', groq: 'Groq', news: 'Объявления' }" :key="tab"
        :color="active === tab ? 'primary' : 'neutral'" :variant="active === tab ? 'soft' : 'ghost'"
        :aria-pressed="active === tab" :disabled="busy" @click="switchTab(tab)">{{ name }}</UButton>
      <UBadge v-if="!editable" color="neutral" variant="subtle">Только чтение</UBadge>
    </div>
    <p v-if="busy && !data" class="muted">Загрузка контента…</p>
    <UButton v-if="!data && error" @click="load">Повторить</UButton>
    <form v-if="guide" :key="guide.id" class="panel stack" @submit.prevent="saveGuide(guide)">
      <div>
        <h3>Получение ключа</h3>
        <p class="muted">{{ guide.id === 'gemini' ? 'generativelanguage.googleapis.com' : 'api.groq.com' }} · Ссылки на консоль и тарифы закреплены за провайдером.</p>
      </div>
      <fieldset class="stack" :disabled="!editable || busy">
        <label>Название консоли<input v-model="guide.title" required maxlength="100"></label>
        <div v-for="(step, i) of guide.steps" :key="i" class="step stack">
          <div class="row">
            <UBadge variant="soft" color="neutral">Шаг {{ i + 1 }}</UBadge>
            <UButton v-if="editable" color="error" variant="ghost" size="xs" :disabled="guide.steps.length === 1" @click="guide.steps.splice(i, 1)">Убрать шаг</UButton>
          </div>
          <textarea v-model="step.text" rows="3" :aria-label="`Текст шага ${i + 1}`" required maxlength="1000" />
          <div class="row">
            <img v-if="step.image" :src="step.image === guide.id ? screenshots[guide.id] : step.image" :alt="`Снимок шага ${i + 1}`">
            <template v-if="editable">
              <label class="shot-file">Снимок без ключей и личных данных<input type="file" accept="image/png,image/jpeg,image/webp" @change="attach($event, step)"></label>
              <UButton v-if="step.image" size="xs" color="neutral" variant="outline" @click="delete step.image">Снять изображение</UButton>
              <UButton v-else-if="i === 0" size="xs" color="neutral" variant="outline" @click="step.image = guide.id">Вернуть снимок входа</UButton>
            </template>
          </div>
        </div>
        <div v-if="editable"><UButton color="neutral" variant="outline" icon="i-lucide-plus" :disabled="guide.steps.length >= 12" @click="guide.steps.push({ text: '' })">Добавить шаг</UButton></div>
        <label>Лимиты и расходы<textarea v-model="guide.cost" required maxlength="1500" rows="3" /></label>
        <label>Частые ошибки<textarea v-model="guide.troubleshooting" required maxlength="3000" rows="4" /></label>
        <div v-if="editable"><UButton type="submit" :loading="busy">Опубликовать инструкцию</UButton></div>
      </fieldset>
    </form>
    <template v-else-if="data">
      <form v-if="announcement" class="panel stack" @submit.prevent="saveAnnouncement(announcement)">
        <h3>{{ announcement.id ? 'Изменить объявление' : 'Новое объявление' }}</h3>
        <fieldset class="stack" :disabled="busy || !editable">
          <label>Заголовок<input v-model="announcement.title" required maxlength="100"></label>
          <label>Текст<textarea v-model="announcement.body" rows="6" required maxlength="2000" /></label>
          <USwitch v-model="announcement.published" label="Показывать всем пользователям приложения" />
          <div class="row">
            <UButton type="submit" :loading="busy">{{ announcement.published ? 'Опубликовать' : 'Сохранить в черновиках' }}</UButton>
            <UButton color="neutral" variant="outline" @click="announcement = undefined">Отмена</UButton>
            <UButton v-if="announcement.id" color="error" variant="ghost" @click="remove(announcement)">Удалить</UButton>
          </div>
        </fieldset>
      </form>
      <template v-else>
        <div v-if="editable"><UButton icon="i-lucide-plus" @click="edit()">Новое объявление</UButton></div>
        <p v-if="!data.announcements.length" class="panel muted">Объявлений пока нет.</p>
        <article v-for="item of data.announcements" :key="item.id" class="panel stack">
          <div class="row">
            <UBadge :color="item.published ? 'success' : 'neutral'" variant="soft">{{ item.published ? 'Опубликовано' : 'Черновик' }}</UBadge>
            <span v-if="item.updated_at" class="muted">{{ new Date(item.updated_at).toLocaleString('ru-RU') }}</span>
            <UButton v-if="editable" color="neutral" size="sm" variant="outline" @click="edit(item)">Изменить</UButton>
          </div>
          <h3>{{ item.title }}</h3>
          <p>{{ item.body }}</p>
        </article>
      </template>
    </template>
    <p v-if="error" class="danger" role="alert">{{ error }}</p>
    <p v-if="feedback" role="status">{{ feedback }}</p>
  </div>
</template>

<style scoped>
.content-editor { overflow-wrap: anywhere; }
fieldset, .step { min-width: 0; }
label { display: grid; gap: 7px; font-size: 13px; }
.step { border-left: 2px solid var(--ui-border-accented); padding-left: 16px; }
.shot-file { min-width: 0; max-width: 100%; color: var(--ui-text-muted); }
.shot-file input { font-size: 12px; max-width: 100%; }
img { max-width: min(230px, 100%); max-height: 120px; border-radius: 6px; }
article p { white-space: pre-wrap; }
textarea { resize: vertical; }
</style>
