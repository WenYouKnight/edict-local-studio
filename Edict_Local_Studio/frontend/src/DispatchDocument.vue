<script setup lang="ts">
import StudioIcon from './StudioIcon.vue'
import {computed,ref,shallowRef,onBeforeUnmount} from 'vue'
import AttachmentPicker from './AttachmentPicker.vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Project,Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{project:Project,title:string,description:string,outline:string}>()
const emit=defineEmits<{close:[],saved:[doc:Document],configure:[],status:[text:string]}>()
const visible=ref(true),busy=ref(false),error=ref('')
const name=ref(props.title||props.project.name+' · 需求规格')
const brief=ref(props.description||props.title||'')
const folders=ref(props.project.folders.map(f=>f.id+':'+f.revision))
const body=ref(''),reviewText=ref(''),editing=ref(false),reviewPassed=ref(false)
const picker=ref<InstanceType<typeof AttachmentPicker>|null>(null)
const goal=computed(()=>folders.value.length?'根据所选项目现有代码还原已实现的需求。'+brief.value:brief.value)
const prompt=computed(()=>[
 folders.value.length?'请根据提供的源码证据编写现状需求规格，保留证据与范围说明。':'请根据所提供资料起草需求规格。不得声称已检查源码。',
 props.outline,props.project.name,props.project.goal,props.project.description,props.project.techStack,props.project.constraints,
 '标题：'+name.value,'用户目标：'+goal.value
].filter(Boolean).join('\n'))
const pending=shallowRef<ReturnType<typeof Desk.DraftRequirement>>()
let active=true
function stop(){
 if(!pending.value)return
 pending.value.cancel()
 pending.value=undefined
}
function close(){
 if(busy.value)visible.value=false
 else emit('close')
}
defineExpose({show:()=>{visible.value=true},stop,busy})
onBeforeUnmount(()=>{active=false;stop()})
async function submit(){
 if(busy.value)return
 error.value=''
 if(!goal.value.trim()||!name.value.trim()){error.value='请填写标题，并选择代码目录或填写需求描述';return}
 if(editing.value&&(!body.value.trim()||body.value.trim()===props.outline.trim())){error.value='请填写需求正文';return}
 let batch
 try{batch=picker.value!.prepare()}catch(e){error.value=String(e);return}
 busy.value=true
 visible.value=false
 emit('status','需求处理中')
 try{
  if(!reviewPassed.value){
   const request=Desk.DraftRequirement(props.project.id,batch.ids,[...folders.value],prompt.value+'\n附件摘要：'+batch.summary,goal.value,name.value,batch.summary,editing.value?body.value:'')
   pending.value=request
   const [draft,review,failure]=await request
   if(!active||pending.value!==request)throw Error('已停止')
   pending.value=undefined
   body.value=draft
   editing.value=true
   reviewText.value=review
   if(failure)throw Error(failure)
   reviewPassed.value=/^\s*通过(?:\s|$)/.test(review)
   if(!reviewPassed.value){emit('status','需求被退回');return}
  }
  if(!active)return
  const doc=await Desk.CreateDocument(props.project.id,name.value,'需求规格',body.value)
  if(active)emit('saved',doc)
 }catch(e){
  if(!active)return
  error.value=e instanceof Error?e.message:String(e)
  emit('status',reviewText.value&&!reviewPassed.value?'需求被退回':/取消|停止|cancel/i.test(error.value)?'需求已取消':'需求处理失败')
 }finally{pending.value=undefined;busy.value=false}
}
</script>
<template>
 <div v-show="visible" class="modal-backdrop" @click.self="close" @keydown.esc.stop="close">
  <form class="modal-card document-modal compose" @submit.prevent="submit">
   <div class="modal-header"><div class="emblem"><StudioIcon name="file"/></div><div><h2>{{editing?'审议需求草稿':'编写需求文档'}}</h2><small>{{project.name}}</small></div><button type="button" class="close-button" aria-label="关闭" @click="close">×</button></div>
   <p v-if="error" role="alert">{{error}}</p>
   <div class="compose-scroll" v-show="!busy">
   <div class="layout" @input="reviewPassed=false">
    <div class="writing">
    <details v-if="reviewText" class="review-note" open><summary>{{reviewPassed?'审议通过':'审议退回 · 草稿已保留，请修改后再提交'}}</summary><pre>{{reviewText}}</pre></details>
    <label>文档标题<input v-model.trim="name" required></label>
    <label>{{folders.length?'根据已有代码还原需求 · 补充说明（可选）':'一句话描述'}}<textarea :rows="editing?2:5" v-model.trim="brief" :required="!folders.length" placeholder="例如，重点梳理订单退款和异常处理"></textarea></label>

    <details v-if="!editing"><summary>查看起草指令</summary><pre>{{prompt}}</pre></details>
    <label v-else>待审议正文<textarea rows="10" v-model="body"></textarea></label>

    </div>
    <aside><h3>参考资料</h3>
    <div v-if="project.folders.length" class="folders">
     <div class="caption"><StudioIcon name="folder"/>代码目录 <span>{{folders.length}} / {{project.folders.length}}</span></div>
     <label v-for="f in project.folders" :key="f.id"><input type="checkbox" v-model="folders" :value="f.id+':'+f.revision"><span>{{f.name}}<small>{{f.path}}</small></span></label>
     <small>{{folders.length?'仅读取勾选目录，发送选取的源码片段给 AI。请排除敏感目录。':'未选目录，仅使用描述与所选附件。'}}</small>
    </div>
    <small v-else>未关联代码目录。可在项目设置添加目录，或使用描述和附件。</small>

    <h4>项目附件</h4>
    <AttachmentPicker ref="picker" :project-id="project.id" :disabled="busy" :with-review="!editing" @changed="reviewPassed=false" />
    </aside>
   </div>

   </div>
   <div class="modal-actions" v-if="busy">
    <button v-if="pending" type="button" class="button secondary" @click="stop">停止请求</button>
    <button type="button" class="button primary" @click="close">后台继续</button>
   </div>
   <div class="modal-actions" v-else>
    <small>{{editing?'通过后保存为草稿':'一次授权 · 起草与审议最多两次请求'}}</small>
    <button v-if="!editing" type="button" class="button secondary" @click="editing=true;body=outline;error=''">手写草稿</button>
    <button v-else type="button" class="button secondary" @click="editing=false;reviewPassed=false;reviewText='';error=''">重新起草</button>
    <button v-if="error" type="button" class="text-button" @click="emit('configure')">其他服务</button>
    <button class="button primary">{{editing?(reviewPassed?'保存草稿':'后台审议'):'后台编写并审议'}}</button>
   </div>
  </form>
 </div>
</template>
<style scoped>
.compose.modal-card{width:min(940px,100%);max-height:min(90vh,820px);display:flex;flex-direction:column;padding:0;overflow:hidden;border-radius:20px}
.compose .modal-header,.compose .modal-actions{margin:0;padding:18px 26px;display:flex;align-items:center;gap:12px;flex:none}
.modal-header{border-bottom:1px solid #e7ecee;justify-content:start}
.modal-header>div:nth-child(2){min-width:0}
.modal-header small{display:block;white-space:nowrap;text-overflow:ellipsis;overflow:hidden}
.modal-header .close-button{margin-left:auto;align-self:center}
.emblem{display:grid;place-items:center;width:42px;height:44px;background:#d9f3e9;border-radius:13px;color:#117261;flex:none}
.emblem svg{width:23px;height:23px}
.modal-header h2{margin:0 0 3px;font-size:19px}
.compose-scroll{overflow:auto;min-height:0}
.review-note{background:#fff6e9;color:#8e4c20;border:1px solid #f5dec1;padding:12px 14px;border-radius:10px;margin-bottom:15px}
.review-note pre{max-height:155px;overflow:auto;margin-bottom:0}
.compose>p{max-height:15vh;overflow:auto;flex:none}
@media(min-width:851px){.compose-scroll{overflow:hidden;display:flex;flex-direction:column}.layout{min-height:0;grid-template-rows:minmax(0,1fr);max-height:calc(90vh - 165px)}.writing,aside{overflow:auto}}
.layout{border:0;padding:0;min-width:0;margin:0;display:grid;grid-template-columns:minmax(0,1fr) minmax(288px,34%)}
.writing,aside{padding:24px 26px;min-width:0}
aside{background:#f6f8fa;border-left:1px solid #e7ecee}
.compose .writing label,h3,h4{margin:0 0 19px;font-size:14px;font-weight:600;color:#2a3746}
h4{margin:20px 0 6px;border-top:1px solid #e0e6e9;padding-top:18px}
.writing input,.writing textarea{padding:12px;font-size:14px;line-height:1.75;margin-top:9px;border-radius:9px}
.caption,.compose .folders label{display:flex;align-items:center;gap:9px;font-size:13px}
.caption span{margin-left:auto;font-size:12px}
.folders{overflow-wrap:anywhere}
.compose .folders label{border:1px solid #e0e6e9;padding:11px;border-radius:10px;background:white;cursor:pointer}
.compose .folders label:has(:checked){background:#ecf8f4;border-color:#acd7c9}
.compose .folders input{width:16px;height:16px;margin:0;accent-color:#157862;flex:none}
small{font-size:12px;color:#596b79;line-height:1.6;font-weight:400}
.folders label small{display:block;margin-top:3px}
details{font-size:13px;color:#357466}
summary{cursor:pointer}
pre,p{white-space:pre-wrap;overflow-wrap:anywhere;line-height:1.8}
pre{font:inherit;line-height:1.8;color:#405163}
p{color:#a04a37;margin:0;padding:12px 26px;background:#fff5ef}
.modal-actions{border-top:1px solid #e7ecee;flex-wrap:wrap}
.modal-actions small{margin-right:auto}
@media(max-width:850px){.layout{grid-template-columns:1fr}.writing,aside{padding:16px}}
</style>
