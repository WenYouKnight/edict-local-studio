<script setup lang="ts">
import {computed,onMounted,onBeforeUnmount,ref} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Model} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'
import type {Job,TextPlan,Role} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'

const props=defineProps<{taskId:string,plan:TextPlan,active:boolean,roles:Role[],models:Model[]}>()
const emit=defineEmits<{changed:[]}>()
const jobs=ref<Job[]>([]),goal=ref(''),deps=ref<number[]>([])
const message=ref(''),adding=ref(false)
const pending=ref(new Set<number>())
const errors=ref<Record<number,string>>({})
const chosen=ref(0),role=ref(''),provider=ref(''),preview=ref('')
const model=computed(()=>props.models.find(m=>m.provider===provider.value))
const enabled=computed(()=>props.active&&props.plan.state==='批准')
const latest=(j:Job)=>j.attempts[0]
const running=(j:Job)=>pending.value.has(j.number)||latest(j)?.state==='执行中'
const complete=(j:Job)=>latest(j)?.state==='已完成'
const waiting=(j:Job)=>j.dependencies.filter(n=>!jobs.value.some(item=>item.number===n&&complete(item)))
const jobRef=(number:number)=>({taskId:props.taskId,version:props.plan.version,number})
let generation=0
let timer:number|undefined
let disposed=false
async function refresh(){
 const token=++generation
 try{
  const list=await Desk.Jobs(props.taskId,props.plan.version)
  if(token!==generation||disposed)return
  jobs.value=list
  window.clearTimeout(timer)
  if(list.some(running)&&props.active)timer=window.setTimeout(refresh,3000)
 }catch(e){message.value=String(e)}
}
onMounted(refresh)
onBeforeUnmount(()=>{
 disposed=true
 window.clearTimeout(timer)
 for(const n of pending.value)void Desk.StopJob(jobRef(n))
})
async function add(){
 if(adding.value)return
 adding.value=true
 message.value=''
 try{
  await Desk.AddJob(props.taskId,props.plan.version,goal.value,deps.value)
  goal.value='';deps.value=[]
  await refresh()
 }catch(e){message.value=String(e)}
 finally{adding.value=false}
}
function select(n:number){
 chosen.value=n;role.value=props.roles[0]?.name??''
 provider.value=props.models[0]?.provider??''
 preview.value=''
}
async function prepare(n:number){
 const name=role.value
 errors.value[n]=''
 try{
  const text=await Desk.PreviewJob(jobRef(n),name)
  if(chosen.value===n&&role.value===name)preview.value=text
 }catch(e){errors.value[n]=String(e)}
}
async function run(n:number){
 if(!model.value||!preview.value||pending.value.has(n))return
 const text=preview.value, agent=role.value, selected=model.value
 select(0)
 pending.value.add(n)
 errors.value[n]=''
 try{await Desk.RunJob(jobRef(n),agent,selected,text)}
 catch(e){errors.value[n]=String(e)}
 finally{
  pending.value.delete(n)
  if(!disposed){await refresh();emit('changed')}
 }
}
</script>
<template>
 <div v-if="enabled||jobs.length" class="queue">
  <header><strong>文本子任务 · {{jobs.filter(complete).length}} / {{jobs.length}} 已完成</strong>
   <button class="text-button" @click="refresh">刷新</button>
  </header>
  <small v-if="enabled">最多同时处理两项。每项单独确认发送，离开此页面会请求停止正在处理的子任务。</small>
  <p v-if="message" role="alert">{{message}}</p>
  <article v-for="j in jobs" :key="j.number">
   <header><b>#{{j.number}} · {{j.goal}}</b>
    <span>{{running(j)?'处理中':complete(j)?'已完成':waiting(j).length?'等待上游':latest(j)?.state||'待派发'}}</span>
   </header>
   <small v-if="j.dependencies.length">依赖 #{{j.dependencies.join('、#')}} <span v-if="waiting(j).length"> · 等待 #{{waiting(j).join('、#')}}</span></small>
   <details v-if="j.attempts.length">
    <summary>执行记录 · {{j.attempts.length}} 次</summary>
    <p v-for="a in j.attempts" :key="a.number">{{new Date(a.started*1000).toLocaleString()}} · {{a.role}} · {{a.model}} · {{a.state}} {{a.output?' · 产物 #'+a.output:''}}</p>
   </details>
   <details v-if="complete(j)"><summary>查看产物 #{{latest(j).output}}</summary><pre>{{plan.outputs[latest(j).output-1]?.body}}</pre></details>
   <button v-if="running(j)&&pending.has(j.number)" class="button secondary small" @click="Desk.StopJob(jobRef(j.number))">请求停止</button>
   <small v-else-if="running(j)">其他会话正在处理或等待中断恢复。认领超过三分钟后可重新派发。</small>
   <template v-else-if="enabled&&!complete(j)&&!waiting(j).length">
    <button v-if="chosen!==j.number" class="button secondary small" @click="select(j.number)">{{j.attempts.length?'重试或改派':'选择角色与模型'}}</button>
    <div v-else>
     <label>执行角色<select v-model="role" @change="preview=''"><option v-for="r in roles" :key="r.name" :value="r.name">{{r.department}} · {{r.name}}</option></select></label>
     <label>执行模型<select v-model="provider" @change="preview=''"><option v-for="m in models" :key="m.provider" :value="m.provider">{{m.provider}} / {{m.name}}</option></select></label>
     <small v-if="!model">请先配置模型连接。</small>
     <label v-if="preview">本次发送至 {{model?.endpoint}}<textarea readonly rows="8" :value="preview"></textarea></label>
     <button v-if="!preview" class="button secondary small" :disabled="!model||!role" @click="prepare(j.number)">预览本次输入</button>
     <button v-else class="button primary small" :disabled="!model||jobs.filter(running).length>=2" @click="run(j.number)">申请发送</button>
     <button class="text-button" @click="select(0)">收起</button>
    </div>
   </template>
   <p v-if="errors[j.number]" role="alert">{{errors[j.number]}}</p>
  </article>
  <details v-if="enabled" :open="!jobs.length">
   <summary>＋ 新增子任务</summary>
   <textarea v-model.trim="goal" maxlength="2000" rows="2" placeholder="例如，列出订单取消流程的验收用例"></textarea>
   <small v-if="jobs.length">所需上游产物（可多选）</small>
   <label v-for="j in jobs" :key="j.number"><input v-model="deps" type="checkbox" :value="j.number"> #{{j.number}} · {{j.goal}}</label>
   <button class="button secondary small" :disabled="!goal||adding" @click="add">加入计划</button>
  </details>
 </div>
</template>
<style scoped>
.queue{display:grid;gap:10px;min-width:0}
header{display:flex;justify-content:space-between;align-items:center;gap:12px}
header span{white-space:nowrap;color:#287459}
article{display:grid;gap:8px;padding:12px;border:1px solid #dae4df;border-radius:8px}
article>button{justify-self:start}
small{color:#63717d;line-height:1.6}
summary{cursor:pointer}
label{display:block;margin:8px 0}
select{display:block;padding:6px;width:100%;border:1px solid #dae4df;border-radius:5px}
pre{white-space:pre-wrap;overflow-wrap:anywhere}
[role=alert]{color:#a3422c}
</style>
