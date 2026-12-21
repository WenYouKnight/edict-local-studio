<script setup lang="ts">
import {computed,onMounted,ref} from 'vue'
import {ListTickets,SaveTicket} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import {Ticket,type WorkLog} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'

const props=defineProps<{source:WorkLog|null}>()
const emit=defineEmits<{changed:[]}>()
const tickets=ref<Ticket[]>([])
const draft=ref(new Ticket({logId:props.source?.id??'',title:props.source?.summary.slice(0,200)??''}))
const note=ref('')
const busy=ref(false)
const error=ref('')
const filter=ref('')
const departments=['工程','质量审核','内容与文档']
const actions:Record<string,string[]>={
  '待处理':['开始','改派','取消'],
  '处理中':['提交','暂停','改派','取消'],
  '已暂停':['开始','改派','取消'],
  '待验收':['验收','退回','改派','取消']
}
const visible=computed(()=>tickets.value.filter(t=>!filter.value||filter.value===t.department))
function select(ticket=new Ticket()){
  draft.value=new Ticket(ticket)
  note.value=''
  error.value=''
}
async function refresh(){
  tickets.value=await ListTickets()
  const current=tickets.value.find(t=>t.id===draft.value.id)
  if(current)select(current)
}
onMounted(()=>refresh().catch(e=>error.value=String(e)))
async function save(action:string){
  if(busy.value)return
  if(['取消','验收'].includes(action)&&!window.confirm('确认'+action+'工单「'+draft.value.title+'」？操作后工单只读。'))return
  busy.value=true
  error.value=''
  try{
    await SaveTicket(draft.value,action,note.value)
    emit('changed')
    filter.value=''
    if(action==='创建')select()
    await refresh()
    if(!draft.value.id&&tickets.value.length)select(tickets.value[0])
  }catch(e){error.value=String(e)}
  finally{busy.value=false}
}
</script>

<template>
  <div class="page-heading">
    <div><div class="eyebrow">部门派发 · 手动跟进</div><h1>独立工单</h1>
      <p>用于会议后续、临时支持和资料整理。研发事项请走任务看板。这里只记录分工，不会调用 AI。</p>
    </div>
    <button class="button primary" :disabled="busy" @click="select()">＋ 新建工单</button>
  </div>
  <div class="tickets">
    <aside>
      <select v-model="filter" aria-label="筛选部门"><option value="">全部部门 · {{ tickets.length }}</option><option v-for="d in departments" :key="d">{{d}}</option></select>
      <button v-for="t in visible" :key="t.id" class="saved-report-item" :disabled="busy" :class="{selected:t.id===draft.id}" @click="select(t)">
        <strong>{{t.title}}</strong><span>{{t.department}} / {{t.owner}} · {{t.status}}</span>
      </button>
      <p v-if="!visible.length">暂无工单</p>
    </aside>
    <section class="report-editor">
      <div v-if="error" class="notice error-notice" role="alert">{{error}}</div>
      <fieldset :disabled="busy">
        <template v-if="!draft.id">
          <h2>{{draft.logId?'从工作记录创建':'新建独立工单'}}</h2>
          <p v-if="draft.logId">沿用来源项目 · {{source?.projectName || '无项目杂项'}}</p>
          <label>标题<input v-model.trim="draft.title" maxlength="200" placeholder="需要跟进的事项"></label>
          <label>验收条件<textarea v-model.trim="draft.criteria" placeholder="需要交付什么，如何确认完成？" rows="3"></textarea></label>
        </template>
        <template v-else>
          <div class="eyebrow">{{draft.status}} · {{draft.logId?'来自工作记录':'独立创建'}}</div>
          <h2>{{draft.title}}</h2>
          <p>验收条件 · {{draft.criteria}}</p>
          <p>最近动态 · {{draft.history[0]}}</p>
        </template>
        <template v-if="!draft.id||actions[draft.status]">
          <div class="pair">
            <label>部门<select v-model="draft.department"><option disabled value="">选择部门</option><option v-for="d in departments" :key="d">{{d}}</option></select></label>
            <label>负责人<input v-model.trim="draft.owner" placeholder="填写姓名"></label>
          </div>
          <label v-if="draft.id">处理说明<textarea v-model.trim="note" rows="3" placeholder="提交时填写结果，暂停或退回时填写原因"></textarea></label>
          <div class="buttons">
            <button v-for="(a,i) in draft.id?actions[draft.status]:['创建']" :key="a" class="button" :class="i?'secondary':'primary'" @click="save(a)">{{a==='取消'?'取消工单':a==='提交'?'提交验收':a}}</button>
          </div>
          <p v-if="draft.id">更换分工请点击“改派”，工单将重新进入待处理。其他操作沿用当前分工。</p>
        </template>
      </fieldset>
      <details v-if="draft.id"><summary>处理历史 · {{draft.revision}}</summary>
        <p v-for="(line,i) in draft.history" :key="i">{{line}}</p>
      </details>
    </section>
  </div>
</template>

<style scoped>
.tickets{display:grid;grid-template-columns:minmax(200px,30%) 1fr;gap:18px;align-items:start;font-size:13px;overflow-wrap:anywhere}
fieldset{padding:0;border:0;min-width:0}
.pair{display:grid;grid-template-columns:1fr 1fr;gap:12px}
.buttons{display:flex;flex-wrap:wrap;gap:8px}
p{white-space:pre-wrap;line-height:1.7;color:#586571}
aside select{width:100%;margin-bottom:10px}
summary{cursor:pointer}
</style>
