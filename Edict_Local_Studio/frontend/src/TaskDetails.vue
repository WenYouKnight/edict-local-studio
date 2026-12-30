<script setup lang="ts">
import {computed,ref} from 'vue'
import {EditTask,CreateDocument,ConfirmDocument,CreateTask,RebindTaskDocument,UpdateTaskStatus,Models,RunCodex,AskModel} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Model} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'
import {nextStep} from './taskStart'
import type {Task,Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{task:Task,documents:Document[],outline:string}>()
const emit=defineEmits<{saved:[message:string,startedId?:string,direct?:boolean],dispatch:[title:string,description:string],document:[doc:Document]}>()
const direct=!props.task.id&&!!props.task.description
const current=ref(props.task)
const title=ref(props.task.title)
const description=ref(props.task.description)
const details=ref({...props.task.details})
const designs=computed(()=>props.documents.filter(d=>d.projectId===props.task.projectId && d.kind==='技术设计' && d.status==='confirmed'))
const key=ref(details.value.designId ? details.value.designId+':'+details.value.designVersion : '')
const design=computed(()=>designs.value.find(d=>d.id+':'+d.version===key.value))
const specKey=ref(props.task.documentId ? props.task.documentId+':'+props.task.documentVersion : '')
const specs=computed(()=>props.documents.filter(d=>d.projectId===props.task.projectId && ['需求规格','缺陷规格'].includes(d.kind) &&
 (d.status==='confirmed'||(d.status==='draft'&&!props.documents.some(x=>x.id===d.id&&x.version>d.version)))))
const spec=computed(()=>specs.value.find(d=>d.id+':'+d.version===specKey.value))
const missing=computed(()=>nextStep(spec.value?.status==='confirmed',{...details.value,designId:design.value?.id||''}))
function selectDraft(doc:Document){
 specKey.value=doc.id+':'+doc.version
 if(!title.value)title.value=doc.title
}
async function confirmSpec(doc:Document){
 busy.value=true
 error.value=''
 try{
  specReviewing.value=true
  const review=await RunCodex(['你是门下省独立审议官。审议这份需求文档的新确认请求。','第一行只能写“通过”或“退回”。检查目标一致性、必要性、范围边界、遗漏、冲突和验收可检查性。','不得读取源码，不得替用户做业务决定。','项目目标：'+(props.task.description||''),'文档标题：'+doc.title,'文档正文：'+doc.body].join('\n'))
  specReviewText.value=review
  if(!/^\s*通过(?:\s|$)/.test(review))throw Error('门下省退回需求文档，请先修改后再确认')
  emit('document',await ConfirmDocument(doc.id,doc.version))
 }
 catch(e){error.value=String(e)}
 finally{specReviewing.value=false;busy.value=false}
}
const error=ref('')
const busy=ref(false),specReviewing=ref(false),specReviewText=ref('')
const writing=ref(false),body=ref(props.outline)
const aiWriting=ref(false),aiModels=ref<Model[]>([]),aiModelIndex=ref(-1),designReviewing=ref(false),designReviewText=ref(''),designReviewPassed=ref(false)
const drafts=computed(()=>props.documents.filter(d=>d.projectId===props.task.projectId && d.kind==='技术设计' && d.status==='draft' && !props.documents.some(x=>x.id===d.id&&x.version>d.version)))
async function editDesign(draft?:Document){
 busy.value=true
 error.value=''
 try{
  if(draft){
   const review=await RunCodex(['你是门下省独立审议官。审议这份已有技术设计的新确认请求。','第一行只能写“通过”或“退回”。检查需求目标一致性、必要性、范围边界、遗漏、冲突、异常恢复和验证可检查性。','不得读取源码，不得替用户做业务决定。','任务：'+title.value,'需求：'+(spec.value?.body||'未绑定需求'),'技术设计：'+draft.body].join('\n'))
   designReviewText.value=review
   designReviewPassed.value=/^\s*通过(?:\s|$)/.test(review)
   if(!designReviewPassed.value)throw Error('门下省退回技术设计，请先修改后再确认')
   const doc=await ConfirmDocument(draft.id,draft.version)
   emit('document',doc)
   key.value=doc.id+':'+doc.version
  }else{
   if(!designReviewPassed.value)throw Error('技术设计尚未通过门下省审议')
   const doc=await CreateDocument(props.task.projectId,title.value+' · 技术设计','技术设计',body.value)
   emit('document',doc)
   writing.value=false
   body.value=props.outline
  }
 }catch(e){error.value=String(e)}
 finally{busy.value=false}
}
async function reviewDesign(){
 if(designReviewing.value||!body.value.trim())return
 designReviewing.value=true;error.value=''
 try{
  const prompt=['你是门下省独立审议官。审议以下技术设计是否服务于已确认需求。',
   '第一行只能写“通过”或“退回”。检查目标一致性、必要性、范围边界、遗漏、冲突、异常恢复和验证可检查性。',
   '不得读取源码，不得替用户做业务决定。','任务：'+title.value,'需求：'+(spec.value?.body||'未绑定需求'),'技术设计：'+body.value].join('\n')
  const result=await RunCodex(prompt)
  designReviewText.value=result;designReviewPassed.value=/^\s*通过(?:\s|$)/.test(result)
  if(!designReviewPassed.value)throw Error('门下省退回技术设计，请修改后再次审议')
 }catch(e){error.value=String(e)}finally{designReviewing.value=false}
}
async function draftDesignWithAI(){
 if(aiWriting.value)return
 aiWriting.value=true;error.value=''
 try{
  if(!aiModels.value.length)aiModels.value=await Models()
  const prompt=['你是中书省技术设计角色。根据已确认需求起草技术设计，不能修改代码。',
   '只覆盖本任务必要的架构、接口、数据结构、迁移、异常恢复和验证方案，未确定内容标记为[待决策]。',
   '项目任务：'+title.value,'任务说明：'+description.value,
   '需求正文：'+(spec.value?.body||'未绑定需求')].join('\n')
  const step={version:0,role:'中书省技术设计',goal:'起草技术设计',stage:'文本建议',dependency:0}
  body.value=aiModelIndex.value<0?await RunCodex(prompt):await AskModel(aiModels.value[aiModelIndex.value],'','',step,prompt)
  writing.value=true
 }catch(e){error.value=String(e)}finally{aiWriting.value=false}
}
defineExpose({selectDraft,busy})
async function save(start=false){
 if(busy.value || !title.value || (start && missing.value))return
 busy.value=true
 error.value=''
 let edited=false
 try{
  const doc=spec.value?.status==='confirmed'?spec.value:null
  if(!current.value.id){
   current.value=await CreateTask(props.task.projectId,title.value,description.value,doc?.id||'',doc?.version||0)
  }else if(doc && (doc.id!==current.value.documentId||doc.version!==current.value.documentVersion)){
   if(!window.confirm('更换任务需求为「'+doc.title+'」v'+doc.version+'？更换后须重新验证。'))return
   current.value=await RebindTaskDocument(current.value.id,doc.id,doc.version)
  }
  const selected=details.value.impact==='design'?design.value:null
  const owner=start&&direct&&!details.value.department&&!details.value.owner?{department:'工程',owner:'开发'}:{}
  await EditTask(current.value.id,current.value.updatedAt,title.value,description.value,{...details.value,...owner,designId:selected?.id||'',designVersion:selected?.version||0})
  edited=true
  if(start)await UpdateTaskStatus(current.value.id,'in_progress')
  emit('saved',start?'任务已移至开发中':'任务已保存',start?current.value.id:undefined,direct)
 }catch(e){
  if(edited)emit('saved','任务已保存，开工失败：'+String(e))
  else error.value=String(e)
 }finally{busy.value=false}
}
</script>
<template>
 <form @submit.prevent="save()">
  <fieldset :disabled="busy || task.status==='done'">
   <p v-if="direct" class="modal-note">开工时默认派发给工程部门的开发角色。单目录项目将直接请求本次编码授权，多目录项目可先选范围。</p>
   <label>任务标题<input required v-model.trim="title" maxlength="200" placeholder="要完成什么？"></label>
   <label>需求文档<select v-model="specKey">
    <option value="" :disabled="!!current.documentId">选择已有需求</option>
    <option v-for="d in specs" :key="d.id+':'+d.version" :value="d.id+':'+d.version">{{d.title}} · v{{d.version}}{{d.status==='draft'?'（待确认）':''}}</option>
   </select></label>
   <button v-if="task.status!=='done'" class="text-button" type="button" @click="emit('dispatch',title,description)">撰写或派发新需求</button>
   <div v-if="spec?.status==='draft'">
    <pre>{{spec.body}}</pre>
    <button class="button secondary small" type="button" :disabled="busy" @click="confirmSpec(spec)">{{specReviewing?'门下审议中…':'提交门下审议并确认'}}</button>
    <details v-if="specReviewText" open><summary>门下省审议结果</summary><pre>{{specReviewText}}</pre></details>
   </div>
   <details v-else-if="spec"><summary>查看需求正文</summary><pre>{{spec.body}}</pre></details>
   <label>改动范围</label>
   <div class="scope">
    <button type="button" :aria-pressed="details.impact==='simple'" @click="details.impact='simple'">常规改动</button>
    <button type="button" :aria-pressed="details.impact==='design'" @click="details.impact='design'">架构、接口、数据结构或迁移</button>
   </div>
   <details :open="!!task.details.question">
   <summary>更多设置</summary>
   <label>说明<textarea v-model="description" rows="2"></textarea></label>
   <div class="fields">
    <label>手动派发<select v-model="details.department"><option value="">未派发</option><option>工程</option><option>质量审核</option><option>内容与文档</option></select></label>
    <label>负责人<input v-model.trim="details.owner" placeholder="派发时填写姓名"></label>
   </div>
   <span>派发须满足开工条件，改派后重新开工验证。仅记录分工，不启动 AI。</span>
   <div class="fields">
    <label>优先级<select v-model="details.priority"><option>标准</option><option>高</option><option>低</option></select></label>
    <label>标签<input v-model.trim="details.tags" placeholder="登录、前端"></label>
    <label>截止日期<input type="date" v-model="details.due"></label>
   </div>
   <label>待决问题<textarea v-model.trim="details.question" rows="2"></textarea></label>
   <details v-if="task.documentBindings?.length"><summary>需求版本历史</summary><div v-for="b in task.documentBindings">{{b.title}} · v{{b.version}}</div></details>
   </details>
   <template v-if="details.impact==='design'">
   <label>技术设计<select v-model="key"><option value="">{{details.impact==='design'?'开工前须绑定已确认设计':'未绑定'}}</option><option v-for="d in designs" :key="d.id+':'+d.version" :value="d.id+':'+d.version">{{d.title}} · v{{d.version}}</option></select></label>
   <button type="button" class="text-button" @click="writing=!writing">{{writing?'收起编辑器':'新建技术设计'}}</button>
   <button type="button" class="text-button" :disabled="aiWriting" @click="draftDesignWithAI">{{aiWriting?'正在起草…':'AI 起草技术设计'}}</button>
   <div v-if="writing">
    <textarea v-model="body" rows="9" aria-label="技术设计正文" @input="designReviewPassed=false"></textarea>
    <button type="button" class="button secondary small" :disabled="designReviewing||!title||!body.trim()||body.trim()===outline.trim()" @click="reviewDesign">{{designReviewing?'审议中…':designReviewPassed?'已通过门下审议':'提交门下审议'}}</button>
    <button type="button" class="button secondary small" :disabled="!title||!body.trim()||!designReviewPassed" @click="editDesign()">保存设计草稿</button>
    <details v-if="designReviewText" open><summary>门下省审议结果 · {{designReviewPassed?'通过':'退回'}}</summary><pre>{{designReviewText}}</pre></details>
   </div>
   <details v-for="draft in drafts" :key="draft.id">
    <summary>审核草稿 · {{draft.title}} v{{draft.version}}</summary>
    <pre>{{draft.body}}</pre>
    <button type="button" class="button secondary small" @click="editDesign(draft)">确认版本并选中</button>
   </details>
   </template>
   <details v-if="design && details.impact==='design'"><summary>查看设计正文</summary><pre>{{design.body}}</pre></details>
  </fieldset>
  <p v-if="error" role="alert">{{error}}</p>
  <div v-if="task.status!=='done'" class="modal-actions">
   <button class="button secondary" :disabled="busy || (writing && details.impact==='design') || spec?.status==='draft'">保存任务</button>
   <template v-if="['needs_info','ready','blocked'].includes(task.status)">
    <button type="button" class="button primary" :disabled="busy || !!missing || !title || (writing && details.impact==='design')" @click="save(true)">{{missing || (direct?'派发并开始开发':task.status==='blocked'?'解除阻塞并开工':'开始开发')}}</button>
   </template>
  </div>
 </form>
</template>
<style scoped>
fieldset{border:none;padding:0;min-width:0}
.scope{display:flex;gap:6px;flex-wrap:wrap}
.scope button{padding:8px 12px;border-radius:6px;border:1px solid #d6dce5;background:white;color:#465164}
.scope button[aria-pressed=true]{background:#eef4ff;border-color:#4772c7;color:#204fa8}
.fields{display:grid;grid-template-columns:1fr 2fr 1fr;gap:12px}
.fields label{margin:0}
pre{white-space:pre-wrap;overflow-wrap:anywhere}
details,span,p{font-size:12px;margin:10px 0}
p{color:#a04a37}
</style>
