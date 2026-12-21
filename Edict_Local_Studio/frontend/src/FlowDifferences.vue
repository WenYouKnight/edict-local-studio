<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { FlowLinks, SaveFlowLinks } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type { FlowStep } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'

const props = defineProps<{
  project:string, scenario:string, title:string, lines:{line:number,text:string}[],
  steps:FlowStep[], hashes:string[], active:number
}>()
defineEmits<{(event:'select',index:number):void,(event:'log',summary:string):void}>()

type Difference = {from:string,to:string,note:string}
const differences = ref<Difference[]>([])
const paths = ref<string[]>([])
const requirements = ref<string[]>([])
const line = ref(0)
const note = ref('')
const error = ref('')
const saving = ref(false)

async function digest(value:string) {
  const result = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(value))
  return Array.from(new Uint8Array(result), b=>b.toString(16).padStart(2,'0')).join('')
}
onMounted(async()=>{
  try {
    const data = await FlowLinks(props.project,props.scenario)
    differences.value = JSON.parse(data || '[]')
    // A shared outcome can occur on several paths. Include every ancestor.
    const ancestors:string[] = []
    paths.value = await Promise.all(props.steps.map((step,i)=>{
      ancestors[i] = (ancestors[step.parent] || '') + props.hashes[i]
      return digest(ancestors[i])
    }))
    requirements.value = await Promise.all(props.lines.map(item=>digest(JSON.stringify(item))))
  } catch(e) { error.value = '无法读取差异记录 · '+String(e) }
})
function locate(id:string) {
  const i = paths.value.indexOf(id)
  return i===paths.value.lastIndexOf(id) ? i : -1
}
const rows = computed(()=>differences.value.map(d=>({
  ...d, requirement:props.lines[requirements.value.indexOf(d.from)], index:locate(d.to)
})))
async function save(next:Difference[]) {
  if(saving.value)return
  saving.value=true
  error.value=''
  try {
    await SaveFlowLinks(props.project,props.scenario,JSON.stringify(next))
    differences.value=next
    note.value=''
  } catch(e){error.value='保存失败 · '+String(e)}
  finally {saving.value=false}
}
function record(){
  const from=requirements.value[line.value], to=paths.value[props.active]
  if(!from || !to || !note.value.trim()) return
  if(locate(to)<0){error.value='无法唯一定位这条路径，请选择其他步骤。';return}
  save([...differences.value,{from,to,note:note.value.trim()}])
}
</script>

<template>
  <h3>人工确认的差异 · {{ differences.length }}</h3>
  <p v-if="error" role="alert">{{ error }}</p>
  <p v-if="!differences.length">尚未登记差异。请逐条核对，未登记的条目仍待核实。</p>
  <div v-for="(row,i) in rows" :key="i" class="difference">
    <div v-if="row.requirement">第 {{row.requirement.line}} 行 · {{ row.requirement.text }}</div>
    <button v-if="row.index>=0" class="text-button" @click="$emit('select',row.index)">{{steps[row.index].label}} · {{steps[row.index].evidence}}</button>
    <strong v-if="!row.requirement || row.index<0">依据已变化或无法唯一定位，请重新核实。</strong>
    <div>{{row.note}}</div>
    <button v-if="row.requirement && row.index>=0" class="text-button" @click="$emit('log',title+' 第 '+row.requirement.line+' 行与实现存在差异 · '+row.note+'（'+steps[row.index].evidence+'）')">记入工作记录</button>
    <button class="text-button" :disabled="saving || !requirements.length" @click="save(differences.filter((_,j)=>i!==j))">移除</button>
  </div>
  <form v-if="lines.length" @submit.prevent="record">
    <select v-model="line" aria-label="需求条目">
      <option v-for="(item,i) in lines" :key="item.line" :value="i">第 {{item.line}} 行 · {{item.text}}</option>
    </select>
    <span>图中选中步骤 · {{ steps[active].label }} · {{ steps[active].evidence }}</span>
    <input v-model="note" placeholder="说明需求与实现的差异，备注保存在本机，请勿填入敏感信息" aria-label="差异说明">
    <button class="button" :disabled="saving || !note.trim() || !requirements.length || steps[active].label.startsWith('待核实')">登记差异</button>
  </form>
</template>

<style scoped>
.difference{padding:12px;margin:10px 0;border-left:3px solid #d29a47;background:#fff8ea;line-height:1.8}
form{display:grid;gap:10px;grid-template-columns:minmax(0,1fr) auto}
select,span{grid-column:1/-1}
input,select{min-width:0;padding:10px;border:1px solid var(--line);border-radius:7px;background:white}
strong,[role=alert]{color:#94530e}
</style>
