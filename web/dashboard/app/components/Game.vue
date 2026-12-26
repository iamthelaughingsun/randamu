<script setup lang="ts">
import { api } from '../api'
const props = defineProps<{role:string}>()
const editable = computed(() => ['admin','owner'].includes(props.role))
interface Stats {
  gear:{title:string;level:number;bonus:number}[]; winter:boolean; total:number;
  classes:Record<string,number>; levels:Record<string,number>; coats:Record<string,number>
}
const names:Record<string,string> = { knight:'Рыцарь', mage:'Маг', ranger:'Следопыт', rogue:'Разбойник' }
const coats = ['Полосатый','Пятнистый','Смокинг','Сиамский','Черепаховый','Маска']
const game = ref<Stats>(), busy = ref(false), error = ref(''), user = ref(''), scarf = ref('mint')
const toast = useToast()
const breakdown = computed(() => {
  const g = game.value
  if (!g) return []
  return [
    { title:'Классы', rows:Object.entries(g.classes).map(([k,n])=>({name:names[k],n})) },
    { title:'Окрасы', rows:Object.entries(g.coats).map(([k,n])=>({name:coats[Number(k)],n})) },
    { title:'Уровни', rows:Object.entries(g.levels).map(([k,n])=>({name:`Ур. ${k}`,n})) },
  ]
})
onMounted(async () => { try { game.value = await api<Stats>('/game') } catch(e) { error.value=(e as Error).message } })
async function save(award:boolean) {
  if (!game.value || !editable.value || busy.value) return
  if (!confirm(award ? `Изменить награду для ${user.value}?` : 'Применить правила ко всем персонажам?')) return
  busy.value=true
  try {
    if (award) await api(`/game/${encodeURIComponent(user.value)}`, 'PUT',{scarf:scarf.value})
    else await api('/game','PUT',{gear:game.value.gear,winter:game.value.winter})
    toast.add({title:'Изменения сохранены',color:'success'})
  } catch(e) { toast.add({title:(e as Error).message,color:'error'}) } finally {busy.value=false}
}
</script>
<template>
  <div v-if="game" class="stack">
    <h2>Создано героев: {{ game.total }}</h2>
    <div class="distribution"><div v-for="group in breakdown" :key="group.title" class="panel stack">
      <h3>{{ group.title }}</h3><span v-if="!group.rows.length" class="muted">Пока нет персонажей</span>
      <div v-for="row in group.rows" :key="row.name" class="row between"><span>{{ row.name }}</span><b>{{ row.n }}</b><UProgress :model-value="row.n" :max="game.total" size="xs"/></div>
    </div></div>
    <form class="panel stack" @submit.prevent="save(false)">
      <h2>Экипировка</h2><p class="muted">Порог первого комплекта фиксирован. Уровни должны строго расти, бонусы не должны уменьшаться. Изменения не влияют на квоты ИИ.</p>
      <fieldset :disabled="!editable || busy" class="stack">
        <div v-for="(item,i) in game.gear" :key="i" class="tier">
          <img :src="`/assets/pixel/gear-${i}.png`" alt="" width="48" height="48">
          <label>Комплект<input v-model.trim="item.title" maxlength="30" required></label>
          <label>Уровень<input v-model.number="item.level" required min="1" max="10000" type="number" :disabled="i===0"></label>
          <label>Бонус<input v-model.number="item.bonus" required min="0" max="10000" type="number"></label>
        </div>
        <UCheckbox v-model="game.winter" label="Зимнее событие: снег у костра"/>
      </fieldset>
      <div v-if="editable"><UButton :loading="busy" type="submit">Сохранить правила</UButton></div>
    </form>
    <form v-if="editable" class="panel stack" @submit.prevent="save(true)"><h2>Персональная награда</h2>
      <div class="row"><input v-model.trim="user" required placeholder="UUID из карточки пользователя" aria-label="UUID игрока" class="grow">
        <select v-model="scarf" aria-label="Шарф"><option value="gold">Золотой шарф</option><option value="mint">Мятный шарф</option><option value="pink">Розовый шарф</option><option value="">Снять шарф</option></select>
        <UButton :disabled="busy" type="submit">Применить</UButton></div>
    </form>
  </div>
  <p v-else-if="error" class="danger">{{ error }}</p>
</template>
<style scoped>
.distribution,.tier{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:16px}.distribution .panel{max-height:320px;overflow:auto;gap:12px}.tier{grid-template-columns:48px minmax(0,1fr) repeat(2,minmax(0,120px));align-items:end}.tier img{image-rendering:pixelated}.tier label{min-width:0}@media(max-width:700px){.distribution{grid-template-columns:1fr}.tier{grid-template-columns:repeat(2,minmax(0,1fr));gap:8px}}
</style>
