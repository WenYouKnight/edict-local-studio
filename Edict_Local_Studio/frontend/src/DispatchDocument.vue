<script setup lang="ts">
import {ref,onMounted,onBeforeUnmount} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Project,Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{project:Project,title:string,description:string,outline:string}>()
const emit=defineEmits<{close:[],saved:[doc:Document],configure:[]}>()
const busy=ref(false),error=ref(''),ready=ref(true)
const name=ref(props.title || props.project.name+' · 需求规格')
const brief=ref(props.description || props.title || '')
const showAdvanced=ref(false)
const prompt=ref(['请作为产品经理，按下列章节补写已有项目的需求规格。仅依据提供的资料，未核实的行为单列为[待决策]，不得声称已检查源码。',props.outline,
 props.project.name,props.project.goal,props.project.description,props.project.techStack,props.project.constraints,props.title,props.description].filter(Boolean).join('\n'))
const body=ref('')
const editing=ref(false),requesting=ref(false),reviewText=ref(''),reviewPassed=ref(false)
const attachments=ref<{name:string,type:string,size:number,text?:string,url?:string,id?:string,storagePath?:string}[]>([])
const attachmentsConfirmed=ref(false)
let pending:ReturnType<typeof Desk.RunCodex>|undefined
function stop(){
 pending?.cancel()
 pending=undefined
}
let active=true
onBeforeUnmount(()=>{active=false;stop();attachments.value.forEach(item=>{if(item.url)URL.revokeObjectURL(item.url)})})
function attachmentKey(){return `edict.attachments.${props.project.id}`}
async function loadAttachments(){try{const saved=await Desk.ListAttachments(props.project.id);attachments.value=saved.map(a=>({id:a.id,name:a.name,type:a.mimeType,size:a.size,text:a.extractedText,storagePath:a.storagePath}))}catch{try{attachments.value=JSON.parse(localStorage.getItem(attachmentKey())||'[]')}catch{attachments.value=[]}}}
function persistAttachments(){localStorage.setItem(attachmentKey(),JSON.stringify(attachments.value.map(({name,type,size,text,id,storagePath})=>({name,type,size,text,id,storagePath}))))}
function runWithAttachments(promptText:string){const ids=attachments.value.map(a=>a.id).filter((id):id is string=>Boolean(id));return ids.length?Desk.RunCodexWithAttachments(promptText,props.project.id,ids):Desk.RunCodex(promptText)}
async function toBase64(file:File){return await new Promise<string>((resolve,reject)=>{const r=new FileReader();r.onload=()=>resolve(String(r.result).split(',')[1]||'');r.onerror=reject;r.readAsDataURL(file)})}
onMounted(loadAttachments)
async function submit(){
 if(busy.value)return
 if(attachments.value.length&&!attachmentsConfirmed.value){error.value='请先确认本次发送的附件清单';return}
 busy.value=true
 error.value=''
 try{
   if(!brief.value.trim())throw Error('请先用一句话说明要做什么')
   prompt.value=['请作为产品经理，按下列章节补写已有项目的需求规格。仅依据提供的资料，未核实的行为单列为[待决策]，不得声称已检查源码。',props.outline,
    props.project.name,props.project.goal,props.project.description,props.project.techStack,props.project.constraints,brief.value,
    '附件摘要：'+attachments.value.map(a=>a.name+'：'+(a.text||'未提取正文')).join('\n')].filter(Boolean).join('\n')
  if(!editing.value){
   requesting.value=true
   pending=runWithAttachments(prompt.value)
   const result=await pending
   if(!pending||!active)return
   requesting.value=false
   pending=undefined
   if(!result.trim())throw Error('模型未返回正文')
   body.value=result
   editing.value=true
  }
  if(editing.value && !reviewPassed.value){
   if(!body.value.trim()||body.value.trim()===props.outline.trim())throw Error('请先填写需求正文')
   const reviewPrompt=['你是门下省独立审议官。审议下面的需求文档是否符合用户目标。',
    '只检查目标一致性、需求必要性、范围边界、遗漏、冲突和验收是否可检查。',
    '第一行只能写“通过”或“退回”，后续列出问题和修改建议。不得替用户做业务决定，不得声称已读取源码。',
    '用户目标：'+brief.value,'文档标题：'+name.value,'文档正文：'+body.value,
    '附件摘要：'+attachments.value.map(a=>a.name+'：'+(a.text||'未提取正文')).join('\n')].join('\n')
   requesting.value=true
   pending=runWithAttachments(reviewPrompt)
   const review=await pending
   if(!pending||!active)return
   requesting.value=false
   pending=undefined
   reviewText.value=review
   reviewPassed.value=/^\s*通过(?:\s|$)/.test(review)
   if(!reviewPassed.value)throw Error('门下省退回文档，请根据审议意见修改后再次审议')
  }
  if(!active)return
  if(!reviewPassed.value)throw Error('文档尚未通过独立审议')
  const doc=await Desk.CreateDocument(props.project.id,name.value,'需求规格',body.value)
  if(active)emit('saved',doc)
 }catch(e){error.value=String(e)}
 finally{pending=undefined;requesting.value=false;busy.value=false}
}
async function chooseAttachments(event:Event){
 const files=Array.from((event.target as HTMLInputElement).files||[])
 attachments.value=[]
 attachmentsConfirmed.value=false
 for(const file of files){
  if(!/^(text\/|image\/)|\.(md|markdown|txt|csv|json|xml|yaml|yml|pdf|doc|docx)$/i.test(file.type+' '+file.name)){error.value=`附件 ${file.name} 类型暂不支持`;continue}
  if(file.size>2*1024*1024){error.value=`附件 ${file.name} 超过 2 MiB，未添加`;continue}
  const item:{name:string,type:string,size:number,text?:string,url?:string,id?:string,storagePath?:string}={name:file.name,type:file.type,size:file.size}
  if(file.type.startsWith('text/')||/\.(md|markdown|txt|csv|json|xml|yaml|yml)$/i.test(file.name)) item.text=await file.text()
  if(file.type.startsWith('image/')) item.url=URL.createObjectURL(file)
  try{const saved=await Desk.SaveAttachment(props.project.id,file.name,file.type,await toBase64(file),item.text||'');item.id=saved.id;item.storagePath=saved.storagePath;item.text=saved.extractedText;attachments.value.push(item)}catch(e){error.value=`附件 ${file.name} 未能保存到项目资料：${String(e)}`}
 }
 persistAttachments()
}
async function removeAttachment(index:number){
 const item=attachments.value[index]
 if(item?.id){try{await Desk.DeleteAttachment(props.project.id,item.id)}catch(e){error.value=`附件删除失败：${String(e)}`;return}}
 if(item?.url)URL.revokeObjectURL(item.url)
 attachments.value.splice(index,1)
 persistAttachments()
}
</script>
<template>
 <div class="modal-backdrop">
  <form class="modal-card document-modal" @submit.prevent="submit">
   <div class="modal-header"><h2>派发需求文档 · 产品经理</h2><button type="button" class="close-button" :disabled="busy" @click="emit('close')">×</button></div>
   <fieldset :disabled="busy">
    <label>文档标题<input v-model.trim="name" required></label>
    <label v-if="!editing">一句话描述<textarea rows="4" v-model.trim="brief" required placeholder="例如：增加一个可以导出周报的功能"></textarea></label>
    <label v-if="!editing">附加资料（可选）<input type="file" multiple accept=".txt,.md,.markdown,.csv,.json,.xml,.yaml,.yml,.pdf,.doc,.docx,image/*" @change="chooseAttachments" :disabled="busy"></label>
    <div v-if="attachments.length" class="attachments"><div v-for="(file,index) in attachments" :key="file.name+index" class="attachment"><img v-if="file.url" :src="file.url" :alt="file.name"><span>{{file.name}} · {{file.text?'已提取文本':file.type.startsWith('image/')?'图片将随请求发送（需服务支持视觉）':'暂未提取正文'}}</span><button type="button" @click="removeAttachment(index)">移除</button></div><label class="attachment-confirm"><input type="checkbox" v-model="attachmentsConfirmed">我确认发送以上附件给当前服务</label></div>
    <button v-if="!editing" type="button" class="text-button" @click="showAdvanced=!showAdvanced">{{showAdvanced?'收起高级选项':'高级选项'}}</button>
    <div v-if="showAdvanced && !editing">
     <small>本次起草和门下审议均使用 CC Switch 当前启用的服务。</small>
     <label>发送预览 · 未读取项目文件<textarea rows="7" v-model.trim="prompt" required></textarea></label>
    </div>
    <label v-else>待审议正文<textarea rows="10" v-model="body" @input="reviewPassed=false"></textarea></label>
    <details v-if="reviewText" open><summary>门下省审议结果 · {{reviewPassed?'通过':'退回'}}</summary><pre>{{reviewText}}</pre></details>
   </fieldset>
   <p v-if="error" role="alert">{{error}}</p>
   <div class="modal-actions">
    <button v-if="!busy && !editing" type="button" class="button secondary" @click="editing=true;body=outline;error=''">手写草稿</button>
    <button v-if="requesting" type="button" class="button secondary" @click="stop">停止请求</button>
    <button v-if="error && !busy && !editing" type="button" class="text-button" @click="emit('configure')">其他服务</button>
    <button v-if="!requesting" class="button primary" :disabled="busy||!ready">{{editing?(reviewPassed?'保存草稿':'提交门下省审议'):'授权派发并审议'}}</button>
   </div>
  </form>
 </div>
</template>
<style scoped>
fieldset{border:0;padding:0;min-width:0}p{color:#a04a37}
.attachments{display:flex;gap:8px;flex-wrap:wrap;margin:8px 0}.attachment{display:flex;align-items:center;gap:6px;border:1px solid #dce5e2;border-radius:7px;padding:5px 8px;font-size:12px}.attachment img{width:28px;height:28px;object-fit:cover;border-radius:4px}.attachment button{border:0;background:transparent;color:#a04a37;cursor:pointer}
</style>
