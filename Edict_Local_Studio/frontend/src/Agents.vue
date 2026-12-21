<script setup lang="ts">
import {computed,onMounted,onBeforeUnmount,ref,watch} from 'vue'
import PlanJobs from './PlanJobs.vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import {Model} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'
import {Role,type Task,type Document,type TextPlan} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{projectId?:string,tasks:Task[],documents:Document[],codex:string}>()
const emit=defineEmits<{changed:[],detected:[path:string]}>()
async function checkCodex(){
 const path=await Desk.CodexPath()
 emit('detected',path)
 status.value=path?await Desk.CheckCodex():'未定位到 CLI，请检查当前 Windows 账户的 Codex 桌面安装或 PATH'
}
const urls:Record<string,string>={OpenAI:'https://api.openai.com/v1/chat/completions',DeepSeek:'https://api.deepseek.com/chat/completions','兼容服务':''}
const config=ref(new Model({provider:'OpenAI',endpoint:urls.OpenAI}))
const key=ref(''),status=ref(''),running=ref(''),busy=ref(false)
const models=ref<Model[]>([]),roles=ref<Role[]>([])
const role=ref(new Role()),provider=ref(''),taskId=ref(''),goal=ref('')
const task=computed(()=>props.tasks.find(t=>t.id===taskId.value&&t.projectId===props.projectId))
const model=computed(()=>models.value.find(m=>m.provider===provider.value))
const answer=ref(''),kind=ref('PRD'),title=ref('')
const plans=ref<TextPlan[]>([]),dependency=ref(0)
const current=computed(()=>plans.value[0]?.updated===task.value?.updatedAt?plans.value[0]:undefined)
const mode=ref('文本建议')
const reviewing=computed(()=>mode.value==='独立审议')
async function loadPlans(){
 const id=taskId.value
 const rows=id?await Desk.Plans(id):[]
 if(id===taskId.value)plans.value=rows
}
watch([taskId,()=>task.value?.updatedAt],()=>{
 plans.value=[];answer.value='';mode.value='文本建议';dependency.value=0;goal.value=''
 loadPlans().catch(e=>status.value=String(e))
})
watch(mode,()=>{
 dependency.value=0
 if(reviewing.value||mode.value==='按计划建议')goal.value=current.value?.goal??''
})
async function control(action:string){
 if(!task.value||!current.value)return
 if(action==='取消'&&!window.confirm('取消该计划并保留历史？'))return
 await Desk.ControlPlan(taskId.value,task.value.updatedAt,current.value.version,action)
 mode.value='文本建议'
 await loadPlans()
}
const context=computed(()=>{
 const t=task.value
 if(!t)return ''
 const docs=props.documents.filter(d=>d.projectId===t.projectId&&d.status==='confirmed'&&
  ((d.id===t.documentId&&d.version===t.documentVersion)||(d.id===t.details.designId&&d.version===t.details.designVersion)))
 return [t.title,t.description,...docs.map(d=>d.kind+' · '+d.title+' v'+d.version+'\n'+d.body)].join('\n')
})
const prompt=computed(()=>[
 '仅提供文本建议，不执行操作。资料不足时指出缺失项，未确认假设逐行以 [待决策] 标记。不要声称已实现或验证。',
 role.value.department+' / '+role.value.name,'输入要求：'+role.value.inputs,'输出格式：'+role.value.outputs,'完成条件：'+role.value.done,
 '目标：'+goal.value,context.value,
 reviewing.value?'独立审议下列计划的范围、依赖和验收条件。第一行只能写批准或退回，后续必须说明理由。\n'+current.value?.body:
 mode.value==='制定计划'?'输出分部门的执行计划，明确依赖、产物和验收标准。':
 mode.value==='按计划建议'?'根据已审议计划提供本角色的建议：\n'+current.value?.body+'\n上游产物：'+(current.value?.outputs[dependency.value-1]?.body??'无'):''
].join('\n'))
async function perform(fn:()=>Promise<void>){
 if(busy.value)return
 busy.value=true;status.value=''
 try{await fn()}catch(e){status.value=String(e)}
 finally{busy.value=false}
}
async function reload(){
 models.value=await Desk.Models()
 if(!model.value)provider.value=models.value[0]?.provider??''
}
onMounted(()=>perform(async()=>{
 roles.value=await Desk.Roles()
 role.value=new Role(roles.value[0])
 await reload()
}))
onBeforeUnmount(()=>{if(running.value)void Desk.StopModel(running.value)})
async function connect(){
 try{await Desk.ConnectModel(config.value,key.value);await reload();status.value='连接测试通过，已加密保存'}
 finally{key.value=''}
}
async function saveRole(){
 await Desk.SaveRole(role.value)
 roles.value=await Desk.Roles()
 status.value='模板已保存'
}
async function send(){
 if(!model.value)return
 const t=task.value
 if(taskId.value&&!t)throw Error('任务已变化')
 if(reviewing.value&&role.value.name.trim()===current.value?.planner)throw Error('请选择不同的审议角色')
 running.value=provider.value
 answer.value=''
 try{
  const step={version:plans.value[0]?.version??0,role:role.value.name.trim(),goal:goal.value,stage:mode.value,dependency:dependency.value}
  const result=await Desk.AskModel(model.value,t?.id??'',t?.updatedAt??'',step,prompt.value)
  if(t?.updatedAt!==task.value?.updatedAt)throw Error('任务已变化，请重新生成')
  answer.value=result
  if(mode.value!=='文本建议'){mode.value='文本建议';await loadPlans()}
 }finally{running.value='';if(t)emit('changed')}
}
async function saveDraft(){
 if(!props.projectId)return
 await Desk.CreateDocument(props.projectId,title.value,kind.value,answer.value)
 status.value='已另存为待确认草稿'
 emit('changed')
}
</script>
<template>
 <div class="page-heading"><div><h1>AI 协作</h1><p>只发送预览文本。输出由你审核，不授予读写项目或运行命令的权限。</p></div></div>
 <div v-if="status" class="notice" role="status">{{status}}</div>
 <button v-if="running" class="button primary" @click="Desk.StopModel(running)">停止 {{running}} 请求</button>
 <fieldset class="agents" :disabled="busy">
  <aside class="report-editor">
   <strong>Codex App Server</strong><small style="overflow-wrap:anywhere">{{codex||'尚未定位到 Codex CLI'}}</small>
   <small>当前只检测连接。无法逐次审批读写和命令时停止执行，请手动实现并补录验证证据。</small>
   <button class="button secondary" @click="perform(checkCodex)">重新检测并检查登录</button>
   <details :open="!models.length"><summary>API 连接</summary>
    <label>服务商<select v-model="config.provider" @change="key='';config.endpoint=urls[config.provider];config.name=''"><option v-for="(_,p) in urls" :key="p">{{p}}</option></select></label>
    <label>完整接口地址<input v-model.trim="config.endpoint" :readonly="config.provider!=='兼容服务'" placeholder="https://…/chat/completions"></label>
    <label>模型名称<input v-model.trim="config.name"></label>
    <label>API Key<input type="password" autocomplete="off" v-model.trim="key"></label>
    <button class="button primary small" @click="perform(connect)">测试并加密保存</button>
    <p v-for="m in models" :key="m.provider">{{m.provider}} / {{m.name}} <button class="button secondary small" @click="perform(async()=>{await Desk.DisconnectModel(m.provider);await reload()})">移除</button></p>
   </details>
   <label>角色模板<select :value="role.name" @change="role=new Role(roles.find(r=>r.name===($event.target as HTMLSelectElement).value))"><option v-for="r in roles" :key="r.name" :value="r.name">{{r.department}} · {{r.name}}</option></select></label>
   <details><summary>编辑或新增角色</summary>
    <label>名称（改名另存）<input v-model.trim="role.name"></label>
    <label>部门<select v-model="role.department"><option>工程</option><option>质量审核</option><option>内容与文档</option></select></label>
    <label>输入<textarea v-model.trim="role.inputs"></textarea></label>
    <label>输出格式<textarea v-model.trim="role.outputs"></textarea></label>
    <label>完成条件<textarea v-model.trim="role.done"></textarea></label>
    <p>工具权限 · 仅生成文本</p>
    <button class="button secondary small" @click="perform(saveRole)">保存模板</button>
   </details>
  </aside>
  <section class="report-editor">
   <label>模型<select v-model="provider"><option disabled value="">请先配置服务商</option><option v-for="m in models" :key="m.provider" :value="m.provider">{{m.provider}} / {{m.name}}</option></select></label>
   <label>任务<select v-model="taskId"><option value="">仅使用下方输入</option><option v-for="t in tasks.filter(x=>x.projectId===projectId)" :key="t.id" :value="t.id">{{t.title}}</option></select></label>
   <label>你的目标和补充资料<textarea rows="4" v-model.trim="goal" :readonly="reviewing||mode==='按计划建议'" placeholder="例如，根据以下用户故事起草需求文档"></textarea></label>
   <label>阶段<select v-model="mode"><option>文本建议</option><option v-if="task">制定计划</option><option v-if="current?.state==='待审议'">独立审议</option><option v-if="current?.state==='批准'">按计划建议</option></select></label>
   <label v-if="mode==='按计划建议'">依赖产物<select v-model="dependency"><option :value="0">无依赖</option><option v-for="(o,i) in current?.outputs" :key="i" :value="i+1">#{{i+1}} · {{o.role}}</option></select></label>
   <div v-if="current">
    <strong>计划 v{{current.version}} · {{current.state}}</strong>
    <button v-if="current.state==='批准'" class="text-button" @click="perform(()=>control('暂停'))">暂停</button>
    <button v-if="current.state==='已暂停'" class="text-button" @click="perform(()=>control('恢复'))">恢复</button>
    <button v-if="['已暂停','待审议','批准'].includes(current.state)" class="text-button" @click="perform(()=>control('取消'))">取消计划</button>
   </div>
   <p v-if="task?.status==='blocked'" class="notice" role="alert">任务已阻塞 · {{ task.details.question || '等待解除阻塞' }}</p>
   <PlanJobs v-if="current" :key="taskId+':'+current.version" :task-id="taskId" :plan="current" :active="task?.status!=='blocked'&&task?.status!=='done'" :roles="roles" :models="models" @changed="loadPlans();emit('changed')"/>
   <details v-for="p in plans" :key="p.version">
    <summary>v{{p.version}} · {{p.planner}} · {{p.state}} · {{p.outputs.length}} 份产物 {{p!==current?'（历史）':''}}</summary>
    <pre>{{p.goal+'\n'+p.body}}</pre>
    <pre v-if="p.reviewer">{{p.reviewer}} · {{p.reason}}</pre>
    <PlanJobs v-if="p!==current" :key="taskId+':'+p.version" :task-id="taskId" :plan="p" :active="false" :roles="roles" :models="models"/>
    <pre v-for="(o,i) in p.outputs" :key="i">#{{i+1}} · {{o.role}} {{o.dependency?'依赖产物 #'+o.dependency:''}}{{'\n'+o.body}}</pre>
   </details>
   <label>发送预览 · {{model?.endpoint}}<textarea readonly rows="7" :value="prompt"></textarea></label>
   <small v-if="task">回复将存入任务时间线并随业务数据备份。请先移除敏感资料。</small>
   <button class="button primary" :disabled="!goal||!model||!role.name" @click="perform(send)">申请本次发送</button>
   <template v-if="answer">
    <label>模型建议 · 待核对<textarea rows="10" readonly :value="answer"></textarea></label>
    <input v-model.trim="title" placeholder="草稿标题">
    <select v-model="kind"><option v-for="k in ['PRD','需求规格','技术设计','测试计划','ADR','复盘']" :key="k">{{k}}</option></select>
    <button class="button secondary" :disabled="!projectId||!title" @click="perform(saveDraft)">另存为当前项目草稿</button>
   </template>
  </section>
 </fieldset>
</template>
<style scoped>
.agents{display:grid;grid-template-columns:30% 1fr;gap:16px;padding:0;border:none;align-items:start;font-size:13px;overflow-wrap:anywhere}
summary{cursor:pointer;font-weight:600}
pre{white-space:pre-wrap;overflow-wrap:anywhere}
label{display:block;margin:6px 0}
input,select{display:block;width:100%;margin-top:5px;border:1px solid #dce4e8;background:white;border-radius:6px;padding:9px}
small{line-height:1.6}
</style>
