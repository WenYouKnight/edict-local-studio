<script setup lang="ts">
import {computed,onMounted,ref} from 'vue'
import {DeleteTicketTemplate,ListTickets,ListTicketTemplates,Roles,SaveTicket,SaveTicketTemplate} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import {Ticket,type TicketTemplate,type Role,type WorkLog} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
import {departmentSuggestions} from './ticketDepartments'

const props=defineProps<{source:WorkLog|null}>()
const emit=defineEmits<{changed:[]}>()
const tickets=ref<Ticket[]>([])
const roles=ref<Role[]>([])
const savedTemplates=ref<TicketTemplate[]>([])
const editingTemplate=ref<TicketTemplate|null>(null)
const showTemplateManager=ref(false)
const draft=ref(new Ticket({logId:props.source?.id??'',title:props.source?.summary.slice(0,200)??''}))
const note=ref('')
const busy=ref(false)
const error=ref('')
const filter=ref('')
const templateId=ref('')
const templates=[
  {id:'research',name:'调研与资料',title:'',department:'',criteria:'目标问题与范围\n资料来源和日期\n结论、证据及未核实内容'},
  {id:'content',name:'内容制作',title:'',department:'',criteria:'目标受众与用途\n交付格式和内容范围\n事实、格式及完整性检查'},
  {id:'design',name:'设计交付',title:'',department:'',criteria:'使用场景与约束\n交付物及规格\n关键状态和检查方式'},
  {id:'operations',name:'运营跟进',title:'',department:'',criteria:'目标与负责人\n时间节点及依赖\n完成证明或结果记录'},
  {id:'custom',name:'自定义',title:'',department:'',criteria:''},
]
const selectedTemplate=computed(()=>templates.find(item=>item.id===templateId.value)||savedTemplates.value.find(item=>item.id===templateId.value))
const departments=computed(()=>departmentSuggestions(roles.value,tickets.value,draft.value.department))
const actions:Record<string,string[]>={
  '待处理':['开始','改派','取消'],
  '处理中':['提交','暂停','改派','取消'],
  '已暂停':['开始','改派','取消'],
  '待验收':['验收','退回','改派','取消']
}
const visible=computed(()=>tickets.value.filter(t=>!filter.value||filter.value===t.department))
function select(ticket=new Ticket()){
  draft.value=new Ticket(ticket)
  templateId.value=''
  note.value=''
  error.value=''
}
function applyTemplate(id:string){
  const template=selectedTemplate.value
  if(!template)return
  if(template.title)draft.value.title=template.title
  if(template.department)draft.value.department=template.department
  if(template.criteria)draft.value.criteria=template.criteria
}
async function refresh(){
  const [nextTickets,nextRoles,nextTemplates]=await Promise.all([ListTickets(),Roles(),ListTicketTemplates()])
  tickets.value=nextTickets
  roles.value=nextRoles
  savedTemplates.value=nextTemplates||[]
  const current=tickets.value.find(t=>t.id===draft.value.id)
  if(current)select(current)
}
function editTemplate(template?:TicketTemplate){editingTemplate.value={id:template?.id||'',name:template?.name||'',title:template?.title||'',department:template?.department||'',criteria:template?.criteria||'',createdAt:template?.createdAt||'',updatedAt:template?.updatedAt||''}}
async function saveTemplate(){
  if(!editingTemplate.value)return
  busy.value=true;error.value=''
  try{await SaveTicketTemplate(editingTemplate.value);editingTemplate.value=null;await refresh()}
  catch(e){error.value=String(e)}finally{busy.value=false}
}
async function deleteTemplate(template:TicketTemplate){
  if(!window.confirm('删除模板「'+template.name+'」？已创建工单不会受影响。'))return
  busy.value=true;error.value=''
  try{await DeleteTicketTemplate(template.id);if(templateId.value===template.id)templateId.value='';await refresh()}
  catch(e){error.value=String(e)}finally{busy.value=false}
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
      <p>适用于调研、内容、设计、运营、行政和临时支持等工作。需要代码实现与研发验收的事项请走任务看板。独立工单只记录人工分工，不调用 AI。</p>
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
          <label>交付模板<select v-model="templateId" @change="applyTemplate(templateId)"><option value="">直接填写</option><option v-for="item in templates" :key="item.id" :value="item.id">{{item.name}}</option><option v-for="item in savedTemplates" :key="item.id" :value="item.id">{{item.name}}</option></select></label>
          <button type="button" class="link-button template-manage" @click="showTemplateManager=!showTemplateManager">{{showTemplateManager?'收起模板管理':'管理自定义模板'}}</button>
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
            <label>部门<input v-model.trim="draft.department" list="ticket-departments" maxlength="80" placeholder="输入部门或工作领域"><datalist id="ticket-departments"><option v-for="d in departments" :key="d" :value="d" /></datalist><small>可自由输入，也可选择常见领域或已有部门。</small></label>
            <label>负责人<input v-model.trim="draft.owner" placeholder="填写姓名"></label>
          </div>
          <label v-if="draft.id">处理说明<textarea v-model.trim="note" rows="3" placeholder="提交时填写结果，暂停或退回时填写原因"></textarea></label>
          <div class="buttons">
            <button v-for="(a,i) in draft.id?actions[draft.status]:['创建']" :key="a" class="button" :class="i?'secondary':'primary'" @click="save(a)">{{a==='取消'?'取消工单':a==='提交'?'提交验收':a}}</button>
          </div>
          <p v-if="draft.id">更换分工请点击“改派”，工单将重新进入待处理。其他操作沿用当前分工。</p>
        </template>
      </fieldset>
      <section v-if="showTemplateManager" class="template-editor" aria-label="自定义模板管理">
        <div v-if="!editingTemplate" class="template-saved-list"><p v-if="!savedTemplates.length">还没有自定义模板。</p><div v-for="item in savedTemplates" :key="item.id" class="template-saved-row"><span>{{item.name}}</span><span><button type="button" class="link-button" @click="editTemplate(item)">编辑</button><button type="button" class="link-button danger" @click="deleteTemplate(item)">删除</button></span></div><button type="button" class="button secondary" @click="editTemplate()">＋ 新建模板</button></div>
        <template v-else>
        <h3>{{editingTemplate.id?'编辑':'新建'}}自定义模板</h3>
        <label>模板名称<input v-model.trim="editingTemplate.name" maxlength="80"></label>
        <label>标题建议<input v-model.trim="editingTemplate.title" maxlength="200"></label>
        <label>默认部门<input v-model.trim="editingTemplate.department" maxlength="80"></label>
        <label>交付条件<textarea v-model.trim="editingTemplate.criteria" maxlength="4000" rows="4"></textarea></label>
        <div class="buttons"><button class="button primary" :disabled="busy" @click="saveTemplate">保存模板</button><button class="button secondary" :disabled="busy" @click="editingTemplate=null">关闭</button></div>
        </template>
      </section>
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
.link-button{border:0;background:transparent;color:var(--accent,#167a72);cursor:pointer;padding:2px}.link-button.danger{color:#a23b3b}.template-manage{margin:-4px 0 12px}.template-editor{margin-top:18px;padding:16px;border:1px solid var(--line,#d9e0e5);border-radius:12px}.template-saved-row{display:flex;justify-content:space-between;padding:8px 0;border-bottom:1px solid var(--line,#d9e0e5)}
p{white-space:pre-wrap;line-height:1.7;color:#586571}
aside select{width:100%;margin-bottom:10px}
summary{cursor:pointer}
</style>
