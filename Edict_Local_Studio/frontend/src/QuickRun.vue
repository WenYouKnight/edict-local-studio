<script setup lang="ts">
import {computed,onMounted,onBeforeUnmount,ref,watch} from 'vue'
import {developmentPrompt,suggestsDevelopment} from './taskStart'
import {Browser} from '@wailsio/runtime'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{projectId?:string,projectName?:string,hasSpec:boolean}>()
const emit=defineEmits<{saved:[doc:Document],develop:[goal:string,doc?:Document]}>()
const prompt=ref(''),answer=ref<string|null>(null),error=ref(''),busy=ref(false),saving=ref(false),reviewText=ref(''),reviewPassed=ref(false)
const attachments=ref<{name:string,type:string,size:number,text?:string,url?:string,id?:string,storagePath?:string}[]>([])
const attachmentsConfirmed=ref(false)
const mode=ref('auto')
const coding=computed(()=>mode.value==='code'||(mode.value==='auto'&&suggestsDevelopment(prompt.value)))
let pending:ReturnType<typeof Desk.RunCodex>|undefined
watch(()=>props.projectId,(_,previous)=>{
 stop()
 answer.value=null
 reviewText.value='';reviewPassed.value=false
 error.value=''
 if(previous)prompt.value=''
})
function stop(){
 const request=pending
 pending=undefined
 request?.cancel()
 busy.value=false
}
const setup=ref('')
const setupLabel=computed(()=>{
 const parts=setup.value.split('|')
 return setup.value.startsWith('ready|')&&parts[1] ? `跟随 CC Switch · ${parts[1]}${parts[2]?' · '+parts[2]:''}` : '跟随 CC Switch 当前服务'
})
async function refreshSetup(){
 try{setup.value=await Desk.CCSwitchStatus()}
 catch{setup.value='unknown'}
}
async function install(){
 try{await Browser.OpenURL('https://ccswitch.io/')}
 catch{error.value='请在浏览器打开 ccswitch.io 下载 CC Switch'}
}
function attachmentKey(){return props.projectId?`edict.attachments.${props.projectId}`:''}
async function loadAttachments(){const key=attachmentKey();if(!key)return;try{const saved=await Desk.ListAttachments(props.projectId||'');attachments.value=saved.map(a=>({id:a.id,name:a.name,type:a.mimeType,size:a.size,text:a.extractedText,storagePath:a.storagePath}))}catch{try{attachments.value=JSON.parse(localStorage.getItem(key)||'[]')}catch{attachments.value=[]}}}
function persistAttachments(){const key=attachmentKey();if(key)localStorage.setItem(key,JSON.stringify(attachments.value.map(({name,type,size,text,id,storagePath})=>({name,type,size,text,id,storagePath}))))}
function runWithAttachments(promptText:string){const ids=attachments.value.map(a=>a.id).filter((id):id is string=>Boolean(id));return props.projectId&&ids.length?Desk.RunCodexWithAttachments(promptText,props.projectId,ids):Desk.RunCodex(promptText)}
async function toBase64(file:File){return await new Promise<string>((resolve,reject)=>{const r=new FileReader();r.onload=()=>resolve(String(r.result).split(',')[1]||'');r.onerror=reject;r.readAsDataURL(file)})}
onMounted(()=>{
 loadAttachments()
 refreshSetup()
 window.addEventListener('focus',refreshSetup)
})
onBeforeUnmount(()=>{
 window.removeEventListener('focus',refreshSetup)
 stop()
 attachments.value.forEach(item=>{if(item.url)URL.revokeObjectURL(item.url)})
})
watch(()=>props.projectId,loadAttachments)
async function run(){
 if(!prompt.value||busy.value||saving.value||(coding.value&&!props.projectId))return
 if(attachments.value.length&&!attachmentsConfirmed.value){error.value='请先确认本次发送的附件清单';return}
 error.value=''
 answer.value=null
 reviewText.value='';reviewPassed.value=false
 busy.value=true
 const context=attachments.value.length?'\n\n用户附加资料：\n'+attachments.value.map(a=>`[${a.name} · ${a.type||'未知类型'} · ${a.size} 字节]\n${a.text||'此附件尚未提取文本，仅记录文件信息。'}`).join('\n') : ''
 const request=runWithAttachments((coding.value?developmentPrompt(prompt.value):prompt.value)+context)
 pending=request
 try{
  const result=await request
  if(pending===request)answer.value=result
 }catch(e){if(pending===request)error.value=String(e)}
 finally{if(pending===request){pending=undefined;busy.value=false}}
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
  if(props.projectId){try{const saved=await Desk.SaveAttachment(props.projectId,file.name,file.type,await toBase64(file),item.text||'');item.id=saved.id;item.storagePath=saved.storagePath;item.text=saved.extractedText}catch(e){error.value=`附件 ${file.name} 未能保存到项目资料：${String(e)}`;continue}}
  attachments.value.push(item)
 }
 persistAttachments()
}
async function removeAttachment(index:number){
 const item=attachments.value[index]
 if(item?.id&&props.projectId){try{await Desk.DeleteAttachment(props.projectId,item.id)}catch(e){error.value=`附件删除失败：${String(e)}`;return}}
 if(item?.url)URL.revokeObjectURL(item.url)
 attachments.value.splice(index,1)
 persistAttachments()
}
async function save(startDevelopment=false){
 if(!props.projectId||saving.value||!answer.value?.trim())return
 saving.value=true
 error.value=''
 try{
  if(!reviewPassed.value){
   const review=['你是门下省独立审议官。审议以下 AI 需求草稿是否符合用户目标。',
    '第一行只能写“通过”或“退回”。检查目标一致性、必要性、范围边界、遗漏、冲突和验收可检查性。',
    '不得读取源码，不得替用户做业务决定。','用户目标：'+prompt.value,'需求草稿：'+answer.value,
    '附件摘要：'+attachments.value.map(a=>a.name+'：'+(a.text||'未提取正文')).join('\n')].join('\n')
   const request=runWithAttachments(review);pending=request
   const result=await request
   if(pending!==request)return
   pending=undefined
   reviewText.value=result;reviewPassed.value=/^\s*通过(?:\s|$)/.test(result)
   if(!reviewPassed.value)throw Error('门下省退回需求，请根据审议意见修改后再次提交')
  }
  const doc=await Desk.CreateDocument(props.projectId,Array.from(prompt.value).slice(0,60).join(''),'需求规格',answer.value)
  if(doc.projectId!==props.projectId)return
   answer.value=null;reviewText.value='';reviewPassed.value=false
  if(startDevelopment)emit('develop',prompt.value,doc)
  else emit('saved',doc)
 }catch(e){error.value=String(e)}
 finally{saving.value=false}
}
</script>
<template>
 <form class="quick" @submit.prevent="run">
  <div class="row">
   <select v-model="mode" aria-label="执行方式" :disabled="busy||saving" @change="answer=null;error=''">
    <option value="auto">自动识别</option><option value="code">开发任务</option><option value="text">文本处理</option>
   </select>
   <input aria-label="一句话指令" placeholder="例如，修复购物车数量计算并补充测试" v-model.trim="prompt" :disabled="busy||saving" @input="answer=null;error=''" required>
   <button v-if="busy" type="button" class="button secondary" @click="stop">停止</button>
   <button v-else class="button primary" :disabled="!prompt||saving||(coding&&!projectId)">{{error?'重试':coding?'起草需求':'执行'}}</button>
  </div>
  <small v-if="busy" role="status">正在执行…</small>
  <small v-else-if="setup==='install'">未检测到 CC Switch。<button type="button" class="text-button" @click="install">下载安装 CC Switch</button>，选择并启用要使用的服务。</small>
  <small v-else-if="setup==='configure'">已检测到 CC Switch。请在其中选择并启用要使用的服务，切回后自动刷新。</small>
  <small v-else>{{setupLabel}} · 本次仅发送指令</small>
  <label class="attachment-picker">附加资料（可选）<input type="file" multiple accept=".txt,.md,.markdown,.csv,.json,.xml,.yaml,.yml,.pdf,.doc,.docx,image/*" @change="chooseAttachments" :disabled="busy||saving"></label>
  <div v-if="attachments.length" class="attachments"><div v-for="(file,index) in attachments" :key="file.name+index" class="attachment"><img v-if="file.url" :src="file.url" :alt="file.name"><span>{{file.name}} · {{file.text?'已提取文本':file.type.startsWith('image/')?'图片将随请求发送（需服务支持视觉）':'暂未提取正文'}}</span><button type="button" @click="removeAttachment(index)">移除</button></div><label class="attachment-confirm"><input type="checkbox" v-model="attachmentsConfirmed">我确认发送以上附件给当前服务</label></div>
  <small v-if="coding">{{projectId?projectName+' · 确认需求后可开始开发，读写前另行授权':'请先选择项目再开始开发'}}
   <button v-if="hasSpec" type="button" class="text-button" :disabled="!prompt||busy||saving" @click="emit('develop',prompt)">直接选已有需求</button>
  </small>
  <p v-if="error" role="alert">{{error}}</p>
  <template v-if="answer!==null">
   <textarea v-if="coding" v-model="answer" :disabled="saving" @input="reviewPassed=false" aria-label="编辑需求草稿" rows="11"></textarea>
   <pre v-else>{{answer}}</pre>
   <details v-if="reviewText" open><summary>门下省审议结果 · {{reviewPassed?'通过':'退回'}}</summary><pre>{{reviewText}}</pre></details>
   <button v-if="projectId&&coding" type="button" class="button primary" :disabled="saving||!answer.trim()" @click="save(true)">{{reviewPassed?'保存并核对开工条件':'提交门下省审议'}}</button>
   <button v-if="projectId" type="button" class="button secondary" :disabled="saving||!answer.trim()" @click="save()">{{reviewPassed?'保存为需求草稿':'提交审议并保存'}}</button>
  </template>
 </form>
</template>
<style scoped>
.quick{padding:16px;background:white;border:1px solid #dee5ec;border-radius:12px;margin-bottom:18px}
.row{display:flex;gap:12px}
input{flex:1;min-width:0;border:none;font-size:15px;padding:8px}
select,textarea{border:1px solid #dce5e2;border-radius:7px;background:#fff;padding:8px;color:#36483e;font-size:12px}
textarea{width:100%;resize:vertical;margin:12px 0;line-height:1.65}
small{display:block;color:#657586;margin:6px 8px 0}
.attachments{display:flex;gap:8px;flex-wrap:wrap;margin:8px}.attachment{display:flex;align-items:center;gap:6px;border:1px solid #dce5e2;border-radius:7px;padding:5px 8px;font-size:12px}.attachment img{width:28px;height:28px;object-fit:cover;border-radius:4px}.attachment button{border:0;background:transparent;color:#a04a37;cursor:pointer}
pre,p{white-space:pre-wrap;overflow-wrap:anywhere;max-height:40vh;overflow:auto;line-height:1.6}
p{color:#a04a37}
</style>

