<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref,watch} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import {ScheduleItem,TeamMember,ScheduleChange,type ScheduleEvent,type Document,type Project} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
import ScheduleFeishu from './ScheduleFeishu.vue'

const props=defineProps<{projects:Project[],initialProjectId?:string}>()
const emit=defineEmits<{openDocs:[project:Project,id?:string,version?:number]}>()
const projectId=ref(props.initialProjectId||'')
const project=computed(()=>props.projects.find(p=>p.id===projectId.value))
const items=ref<ScheduleItem[]>([]),people=ref<TeamMember[]>([]),members=ref<TeamMember[]>([]),docs=ref<Document[]>([])
const editing=ref<ScheduleChange>(),editMembers=ref<TeamMember[]>([])
const busy=ref(false),loading=ref(false),error=ref(''),message=ref('')
const pane=ref(''),person=ref(new TeamMember()),existing=ref('')
const fresh=()=>({doc:'',memberId:'',requester:'我',dueDate:''})
const draft=ref(fresh())
const states:Record<string,string>={planned:'待开始',in_progress:'开发中',testing:'测试中',blocked:'受阻',review:'待验收',completed:'已完成'}
const owner=ref(''),search=ref(''),stage=ref(''),filter=ref('active')
const clock=ref(new Date()),threshold=ref(3)
let timer:number
const day=(d:Date)=>Date.UTC(d.getFullYear(),d.getMonth(),d.getDate())/86400000
const days=(x:ScheduleItem)=>Date.parse(x.dueDate)/86400000-day(clock.value)
const idle=(x:ScheduleItem)=>day(clock.value)-day(new Date(x.progressAt))
const stamp=(s:string)=>new Date(s).toLocaleString('zh-CN',{hour12:false})
const tabs:Record<string,string>={active:'未完成',today:'今天截止',soon:'近 7 天',late:'已逾期',stale:'长期未更新',completed:'已完成',all:'全部'}
const cards={working:'开发与测试',soon:'近 7 天截止',late:'已逾期',review:'待验收'}
function matches(x:ScheduleItem,key:string){
 if(key==='all')return true
 if(x.status==='completed')return key==='completed'
 switch(key){
 case 'today':return days(x)===0
 case 'soon':return days(x)>=0&&days(x)<=7
 case 'late':return days(x)<0
 case 'stale':return idle(x)>=threshold.value
 case 'working':return ['in_progress','testing'].includes(x.status)
 case 'review':return x.status==='review'
 default:return key==='active'
 }
}
function timing(x:ScheduleItem){
 if(x.status==='completed')return x.completedAt?'验收于 '+stamp(x.completedAt):'已完成'
 const n=days(x)
 return n<0?'逾期 '+(-n)+' 天':n===0?'今天截止':n===1?'明天截止':'还剩 '+n+' 天'
}
const scoped=computed(()=>items.value.filter(x=>!projectId.value||x.projectId===projectId.value))
const visible=computed(()=>scoped.value.filter(x=>matches(x,filter.value)&&(!owner.value||owner.value===x.memberId)&&(!stage.value||stage.value===x.status)&&
 [x.documentTitle,x.projectName,x.memberName,x.requester,x.progress].join(' ').toLowerCase().includes(search.value.toLowerCase())))
const choices=computed(()=>docs.value.filter(d=>['需求规格','缺陷规格'].includes(d.kind)&&d.status==='confirmed'&&!scoped.value.some(x=>x.documentId===d.id&&x.documentVersion===d.version)))
const requesters=computed(()=>[...new Set(['我',...people.value.map(m=>m.name),...items.value.map(x=>x.requester)])])
const available=computed(()=>people.value.filter(m=>!members.value.some(x=>x.id===m.id)))
const workload=computed(()=>people.value.map(m=>{
 const tasks=items.value.filter(x=>x.memberId===m.id)
 const month=clock.value.toLocaleDateString('zh-CN',{year:'numeric',month:'numeric'})
 return {m,open:tasks.filter(x=>matches(x,'active')).length,late:tasks.filter(x=>matches(x,'late')).length,
 done:tasks.filter(x=>x.completedAt&&new Date(x.completedAt).toLocaleDateString('zh-CN',{year:'numeric',month:'numeric'})===month).length}
}))
function choose(key:string){filter.value=key;owner.value='';stage.value='';search.value=''}
function toggle(key:string){pane.value=pane.value===key?'':key;error.value='';message.value=''}
const historyId=ref(''),events=ref<ScheduleEvent[]>([]),historyBusy=ref(false),historyError=ref('')
let serial=0,histSerial=0
async function history(id:string){
 const request=++histSerial
 historyId.value=id;events.value=[];historyError.value='';historyBusy.value=!!id
 if(!id)return
 try{const rows=await Desk.ScheduleHistory(id);if(request===histSerial)events.value=rows}
 catch(e){if(request===histSerial)historyError.value=String(e)}
 finally{if(request===histSerial)historyBusy.value=false}
}
async function refresh(){
 const request=++serial,id=projectId.value
 loading.value=true;error.value=''
 try{
 const [all,directory,team,documents]=await Promise.all([Desk.ListSchedule(''),Desk.ListTeamMembers(),id?Desk.ListProjectMembers(id):[],id?Desk.ListDocuments(id):[]])
 if(request!==serial)return
 items.value=all;people.value=directory;members.value=team;docs.value=documents
 }catch(e){if(request===serial)error.value=String(e)}
 finally{if(request===serial)loading.value=false}
}
async function act(fn:()=>Promise<string>){
 if(busy.value)return
 busy.value=true;error.value='';message.value=''
 try{message.value=await fn();await refresh()}catch(e){error.value=String(e)}
 finally{busy.value=false}
}
function savePerson(){
 act(async()=>{
 const saved=await Desk.SaveTeamMember(person.value)
 const add=!person.value.id&&!!projectId.value
 person.value=new TeamMember()
 if(add)await Desk.AddProjectMember(projectId.value,saved.id)
 existing.value=''
 return add?'已加入当前项目':'人员库已更新'
 })
}
function reuse(){act(async()=>{await Desk.AddProjectMember(projectId.value,existing.value);existing.value='';return '成员已加入项目'})}
function remove(m:TeamMember){
 if(window.confirm('从本项目移除 '+m.name+'？人员库会保留此人。'))act(async()=>{await Desk.RemoveProjectMember(projectId.value,m.id);return '已移出项目'})
}
function openDocument(x:ScheduleItem){
 const p=props.projects.find(v=>v.id===x.projectId)
 if(p)emit('openDocs',p,x.documentId,x.documentVersion)
}
function create(){
 act(async()=>{
 const doc=choices.value.find(d=>d.id+':'+d.version===draft.value.doc)
 if(!doc)throw Error('请选择已确认的需求')
 const {requester,memberId,dueDate}=draft.value
 await Desk.SaveSchedule(new ScheduleItem({projectId:projectId.value,documentId:doc.id,documentVersion:doc.version,memberId,requester,dueDate,status:'planned'}))
 draft.value=fresh();pane.value='';choose('active');return '已加入排期'
 })
}
async function edit(x:ScheduleItem){
 if(busy.value)return
 busy.value=true;error.value='';message.value=''
 try{
 editMembers.value=await Desk.ListProjectMembers(x.projectId)
 editing.value=new ScheduleChange({id:x.id,expected:x.updatedAt,requester:x.requester,memberId:x.memberId,dueDate:x.dueDate,status:x.status})
 }catch(e){error.value=String(e)}finally{busy.value=false}
}
function update(decision=''){
 const c=editing.value
 if(!c)return
 act(async()=>{
 await Desk.ChangeSchedule({...c,decision})
 editing.value=undefined
 if(historyId.value===c.id)await history(c.id)
 return decision==='accept'?'已验收通过，可在已完成中查看':decision==='reject'?'已退回开发':'已保存，变更已记入历史'
 })
}
watch(projectId,()=>{
 members.value=[];docs.value=[];existing.value='';draft.value=fresh();person.value=new TeamMember()
 choose('active');history('');refresh()
})
onMounted(()=>{refresh();timer=window.setInterval(()=>clock.value=new Date(),60000)})
onUnmounted(()=>window.clearInterval(timer))
</script>
<template>
<div class="schedule">
 <header class="page-heading">
  <div><div class="eyebrow">交付跟踪 · {{scoped.length}} 项</div><h1>项目排期</h1>
   <select aria-label="项目" v-model="projectId" :disabled="busy||!!editing"><option value="">全部项目</option><option v-for="p in projects" :key="p.id" :value="p.id">{{p.name}}</option></select>
  </div>
  <div class="row">
   <button v-for="(name,key) in {people:'人员库',feishu:'飞书提醒',create:'＋ 新增排期'}" :key="key" class="button" :class="key==='create'?'primary':'secondary'" :aria-expanded="pane===key" :disabled="busy||!!editing" @click="toggle(key)">{{pane===key?'收起':name}}</button>
  </div>
 </header>
 <p v-if="error" role="alert" class="error">{{error}} <button class="text-button" @click="editing=undefined;refresh()">放弃编辑并刷新</button></p>
 <p v-if="message" role="status" class="success">{{message}}</p>
 <div class="metrics">
  <button v-for="(name,key) in cards" :key="key" :class="[key,{chosen:filter===key}]" :disabled="!!editing" @click="choose(filter===key?'active':key)">
   <span>{{name}}</span><strong>{{scoped.filter(x=>matches(x,key)).length}}</strong>
  </button>
 </div>
 <datalist id="requesters"><option v-for="name in requesters" :key="name" :value="name"/></datalist>
 <section v-show="pane==='feishu'" class="box"><ScheduleFeishu @threshold="threshold=$event||3"/></section>
 <section v-if="pane==='people'" class="box">
  <h2>人员库 <small>所有项目共用 · 编辑资料会同步到所有项目</small></h2>
  <form @submit.prevent="savePerson">
   <label>姓名<input required maxlength="80" v-model.trim="person.name"></label>
   <label>部门<input maxlength="80" v-model.trim="person.department"></label>
   <label>岗位 / 职责<input maxlength="120" placeholder="例如 后端开发" v-model.trim="person.role"></label>
   <label>备注<input maxlength="500" v-model.trim="person.notes"></label>
   <button class="button primary" :disabled="busy||loading">{{person.id?'保存资料':project?'新增并加入项目':'新增人员'}}</button>
   <button v-if="person.id" type="button" class="text-button" @click="person=new TeamMember()">取消</button>
  </form>
  <template v-if="project">
   <h3>{{project.name}} · 项目组员</h3>
   <div class="row"><button v-for="m in members" :key="m.id" class="chip" :disabled="busy" @click="remove(m)">{{m.name}} · {{m.role||'未填职责'}} ×</button>
   <span v-if="!members.length">暂未添加组员</span>
   <select v-if="available.length" v-model="existing"><option value="">选择已有人员</option><option v-for="m in available" :key="m.id" :value="m.id">{{m.name}} · {{m.department}} {{m.role}}</option></select>
   <button v-if="available.length" class="button secondary" :disabled="busy||!existing" @click="reuse">加入项目</button></div>
  </template>
  <p v-else>在顶部选择项目后，可将已有人员加入项目。</p>
  <h3>跨项目工作量</h3>
  <div v-for="{m,open,late,done} in workload" :key="m.id" class="person row">
   <b>{{m.name}}</b><span>{{m.department}} {{m.role}} {{m.notes}}</span>
   <span>未完成 {{open}} · 逾期 {{late}} · 本月验收 {{done}}</span>
   <button class="text-button" @click="person=new TeamMember(m)">编辑</button>
  </div>
 </section>
 <section v-if="pane==='create'" class="box">
  <h2>加入排期 · {{project?.name||'请先在顶部选择项目'}}</h2>
  <template v-if="project&&!loading">
   <form v-if="choices.length&&members.length" @submit.prevent="create">
    <label>已确认的需求<select required v-model="draft.doc"><option value="">选择文档</option><option v-for="d in choices" :key="d.id+':'+d.version" :value="d.id+':'+d.version">{{d.title}} · v{{d.version}}</option></select></label>
    <label>需求人<input required list="requesters" maxlength="80" v-model.trim="draft.requester"></label>
    <label>负责人<select required v-model="draft.memberId"><option value="">选择组员</option><option v-for="m in members" :key="m.id" :value="m.id">{{m.name}} · {{m.role}}</option></select></label>
    <label>截止日期<input type="date" required v-model="draft.dueDate"></label>
    <button class="button primary" :disabled="busy">加入排期</button>
   </form>
   <p v-if="!members.length">尚无可分配的项目组员。<button class="text-button" @click="toggle('people')">添加组员</button></p>
   <p v-if="!choices.length">没有可排期的已确认文档。<button class="text-button" @click="emit('openDocs',project)">编写或确认需求</button></p>
  </template>
 </section>

 <fieldset :disabled="!!editing||busy">
  <div class="row filters">
   <button v-for="(name,key) in tabs" :key="key" :class="{chosen:filter===key}" @click="choose(String(key))">{{name}}{{key==='stale'?' · '+threshold+'天':''}}</button>
  </div>
  <div class="row search">
   <input type="search" v-model.trim="search" aria-label="搜索" placeholder="搜索需求、项目、人员或进度">
   <select aria-label="负责人" v-model="owner"><option value="">全部负责人</option><option v-for="m in people" :key="m.id" :value="m.id">{{m.name}} {{m.role}}</option></select>
   <select aria-label="状态" v-model="stage" @change="filter='all'"><option value="">全部状态</option><option v-for="(label,key) in states" :key="key" :value="key">{{label}}</option></select>
   <span>{{visible.length}} 项 · 截止日期升序</span>
  </div>
 </fieldset>
 <div v-if="loading" class="empty">正在加载排期…</div>
 <div v-else-if="!visible.length" class="empty">
  <h2>{{scoped.length?'没有符合条件的排期':'还没有排期'}}</h2>
  <button v-if="scoped.length" class="button secondary" @click="choose('all')">查看全部</button>
  <button v-else class="button secondary" @click="pane='create'">添加第一项排期</button>
 </div>
 <article v-for="x in visible" :key="x.id" class="box" :class="{over:matches(x,'late'),done:x.status==='completed'}">
  <div class="summary">
   <div class="date"><strong>{{x.dueDate}}</strong><span>{{timing(x)}}</span><small v-if="x.extensions||x.originalDue!==x.dueDate">基准 {{x.originalDue}} · 延期 {{x.extensions}} 次</small></div>
   <div>
    <small>{{x.projectName}} · 需求 v{{x.documentVersion}}</small>
    <h2>{{x.documentTitle}} <span class="chip">{{states[x.status]}}</span></h2>
    <div>需求人 {{x.requester}}　负责人 {{x.memberName}} {{x.memberRole}}</div>
    <p class="progress">{{x.progress||'尚未填写进度'}}</p>
    <small :class="{warn:matches(x,'stale')}">进度更新于 {{stamp(x.progressAt)}} {{matches(x,'stale')?' · '+idle(x)+' 天未更新':''}}</small>
   </div>
   <div class="actions">
    <button v-if="projects.some(p=>p.id===x.projectId)" class="text-button" :disabled="!!editing" @click="openDocument(x)">需求文档</button>
    <button v-if="x.status!=='completed'&&editing?.id!==x.id" class="button secondary" :disabled="busy||!!editing" @click="edit(x)">{{x.status==='review'?'去验收':'更新进度 / 调整'}}</button>
    <button class="text-button" @click="history(historyId===x.id?'':x.id)">{{historyId===x.id?'收起历史':'查看历史'}}</button>
   </div>
  </div>
  <form v-if="editing&&editing.id===x.id" @submit.prevent="update()">
   <label>需求人<input required maxlength="80" list="requesters" v-model.trim="editing.requester"></label>
   <label>负责人<select required v-model="editing.memberId"><option v-for="m in editMembers" :key="m.id" :value="m.id">{{m.name}} · {{m.role}}</option></select></label>
   <label>截止日期<input required type="date" v-model="editing.dueDate"></label>
   <label>进度状态<select v-model="editing.status" :disabled="x.status==='review'"><option v-for="k in Object.keys(states).filter(s=>s!=='completed')" :key="k" :value="k">{{states[k]}}</option></select></label>
   <label v-if="editing.dueDate>x.dueDate" class="wide">延期原因<input required maxlength="500" v-model.trim="editing.reason"></label>
   <label class="wide">本次进度 / 验收意见<textarea rows="3" maxlength="2000" v-model.trim="editing.progress" placeholder="留空保留最新进度，验收退回时请填写原因"></textarea></label>
   <template v-if="x.status==='review'">
    <button type="button" class="button primary" :disabled="busy" @click="update('accept')">确认验收通过</button>
    <button type="button" class="button secondary" :disabled="busy||!editing.progress" @click="update('reject')">退回开发</button>
   </template>
   <button class="button secondary" :disabled="busy">保存变更</button>
   <button type="button" class="text-button" :disabled="busy" @click="editing=undefined;error=''">取消</button>
   <span v-if="error" class="warn">{{error}}</span>
  </form>
  <div v-if="historyId===x.id" class="timeline">
   <h3>进度历史 · {{events.length}} 条</h3>
   <p v-if="historyBusy">正在读取…</p>
   <p v-else-if="historyError">{{historyError}} <button class="text-button" @click="history(x.id)">重试</button></p>
   <p v-else-if="!events.length">暂无历史</p>
   <div v-for="(entry,i) in events" :key="i">
    <small>{{stamp(entry.createdAt)}}</small>　<b>{{states[entry.status]}}</b>
    <p v-if="entry.changes">{{entry.changes}}</p>
    <p v-if="entry.reason" class="warn">延期原因 · {{entry.reason}}</p>
    <p v-if="entry.progress" class="progress">{{entry.progress}}</p>
   </div>
  </div>
 </article>
</div>
</template>
<style scoped>
.schedule{font-size:13px;color:#44534f;overflow-wrap:anywhere}
.row,form{display:flex;flex-wrap:wrap;gap:10px;align-items:center}
header{flex-wrap:wrap}
header select{min-width:180px}
fieldset{padding:0;border:0;min-width:0;margin:20px 0 14px}
.metrics{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px}
.metrics button,.box{border:1px solid var(--line);border-radius:14px;padding:18px;background:var(--surface);box-shadow:0 2px 5px #233e3204}
.metrics button{display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:6px;color:var(--accent);cursor:pointer;font-weight:600}
.metrics button:hover,.metrics button.chosen{border-color:var(--accent);background:color-mix(in srgb,var(--accent) 6%,white)}
.metrics strong{font-size:26px;font-variant-numeric:tabular-nums}
.working{--accent:#266655}.soon{--accent:#96620e}.late{--accent:#b84935}.review{--accent:#545da4}
.filters{gap:4px;margin-bottom:12px}
.filters button{background:none;cursor:pointer;padding:7px 10px;border:0;border-radius:8px;font-size:12px}
.filters button.chosen,.filters button:hover,.chip,.success{background:var(--green-pale);color:var(--green-dark)}
.search input{flex:1;min-width:170px}
.search span,small{color:#697870;font-size:12px;font-weight:400}
.box{margin-top:12px}
h2,h3{margin:5px 0 9px;color:var(--ink);font-size:16px}
h3{font-size:14px;margin-top:20px}
.person{padding:10px 0;border-top:1px solid var(--line)}
.person span:first-of-type{flex:1}
form{align-items:end;margin-top:15px}
label,.actions,.date{display:grid;gap:6px;font-size:12px;min-width:0}
input,select,textarea{max-width:100%;min-width:0;padding:9px 10px;border:1px solid #dce4e0;border-radius:8px;background:white;color:#293d35}
textarea{resize:vertical}
.wide{flex-basis:100%}
.chip{border-radius:20px;font-size:11px;padding:4px 9px;border:0;vertical-align:middle}
button.chip{cursor:pointer}
.summary{display:grid;grid-template-columns:155px minmax(0,1fr) auto;gap:16px;align-items:center}
.date strong{font-size:17px;font-variant-numeric:tabular-nums}
.over{border-left:3px solid #c15b47}
.over .date,.warn,.error{color:#aa422d}
.done .date{color:var(--green)}
.progress{white-space:pre-wrap;line-height:1.6;margin:8px 0}
.text-button{font-size:12px}
.timeline,article form{border-top:1px solid var(--line);padding-top:12px;margin-top:16px}
.timeline>div{position:relative;margin-left:6px;border-left:2px solid #d6e6de;padding:0 0 14px 18px}
.timeline>div:before{content:'';position:absolute;left:-5px;top:5px;width:8px;height:8px;border-radius:50%;background:var(--green)}
.timeline p{margin:5px 0}
.empty{padding:45px;text-align:center;border:1px dashed #c8d8d1;border-radius:12px}
.error,.success{padding:10px;border-radius:8px}
.error{background:#fff1ef}
@media(max-width:1120px){.metrics{grid-template-columns:1fr 1fr}.summary{grid-template-columns:125px minmax(0,1fr)}.actions{grid-column:2;display:flex}}
</style>
