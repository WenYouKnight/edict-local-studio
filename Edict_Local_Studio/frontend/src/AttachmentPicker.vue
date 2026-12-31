<script setup lang="ts">
import StudioIcon from './StudioIcon.vue'
import {computed,onBeforeUnmount,ref,watch} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'

const props=defineProps<{projectId?:string,disabled:boolean,withReview?:boolean}>()
const emit=defineEmits<{changed:[]}>()
type Item={id?:string,name:string,type:string,text?:string,url?:string,size:number,selected:boolean,missing?:boolean}
const files=ref<Item[]>([])
const selected=computed(()=>files.value.filter(f=>f.selected))
const confirmed=ref(false),loading=ref(false),error=ref('')
let generation=0
function changed(){
 confirmed.value=false
 emit('changed')
}
function clear(){
 generation++
 for(const item of files.value)if(item.url)URL.revokeObjectURL(item.url)
 files.value=[]
 confirmed.value=false
}
onBeforeUnmount(clear)
async function load(){
 clear()
 const current=generation,project=props.projectId
 error.value=''
 loading.value=!!project
 if(!project)return
 try{
  const saved=await Desk.ListAttachments(project)
  if(current!==generation)return
  files.value=saved.map(a=>({id:a.id,name:a.name,type:a.mimeType,size:a.size,text:a.extractedText,selected:false,missing:!a.storagePath}))
 }catch(e){if(current===generation)error.value='读取项目附件失败，请重试。'+String(e)}
 finally{if(current===generation)loading.value=false}
}
watch(()=>props.projectId,load,{immediate:true})
async function toBase64(file:File){
 return new Promise<string>((resolve,reject)=>{
  const r=new FileReader()
  r.onload=()=>resolve(String(r.result).split(',')[1]||'')
  r.onerror=()=>reject(r.error)
  r.readAsDataURL(file)
 })
}
async function choose(event:Event){
 const input=event.target as HTMLInputElement
 const list=Array.from(input.files||[])
 input.value=''
 const current=generation,project=props.projectId
 loading.value=true
 error.value=''
 changed()
 try{
  for(const file of list){
   if(current!==generation)return
   try{
    const image=file.type.startsWith('image/')
    const text=file.type.startsWith('text/')||/\.(md|markdown|txt|csv|json|xml|yaml|yml)$/i.test(file.name)
    if(!text&&!image&&!/\.(pdf|docx?)$/i.test(file.name))throw Error('不支持该类型')
    if(file.size>2*1024*1024)throw Error('超过 2 MiB')
    if(!project&&!text)throw Error('请先选择项目再添加非文本资料')
    const item:Item={name:file.name,type:file.type,size:file.size,selected:true}
    if(text)item.text=await file.text()
    if(project){
     const data=await toBase64(file)
     if(current!==generation)return
     const saved=await Desk.SaveAttachment(project,file.name,file.type,data,item.text||'')
     item.id=saved.id
     item.text=saved.extractedText
    }
    if(current!==generation)return
    if(image)item.url=URL.createObjectURL(file)
    files.value.push(item)
   }catch(e){if(current===generation)error.value+=file.name+' 添加失败 · '+String(e)+' '}
  }
 }finally{if(current===generation)loading.value=false}
}
async function remove(item:Item){
 const current=generation
 if(item.id&&!window.confirm('从项目中永久删除「'+item.name+'」？仅取消发送请取消勾选。'))return
 loading.value=true
 changed()
 try{
  if(item.id&&props.projectId)await Desk.DeleteAttachment(props.projectId,item.id)
  if(current!==generation)return
  if(item.url)URL.revokeObjectURL(item.url)
  files.value=files.value.filter(f=>f!==item)
 }catch(e){if(current===generation)error.value='删除失败 · '+String(e)}
 finally{if(current===generation)loading.value=false}
}
// Capture the reviewed list once for a single submit, including its advertised review step.
function prepare(){
 if(loading.value)throw Error('请等待附件处理完成')
 if(selected.value.length&&!confirmed.value)throw Error('请先确认本次发送的附件清单')
 confirmed.value=false
 const project=props.projectId
 const ids=selected.value.flatMap(f=>f.id?[f.id]:[])
 const summary=selected.value.map(f=>'['+f.name+' · '+f.size+' 字节]\n'+(f.text||'未提取正文')).join('\n')
 return {summary,ids,run:(prompt:string)=>{
  if(project!==props.projectId)throw Error('项目已切换，请重新选择附件')
  return project&&ids.length?Desk.RunCodexWithAttachments(prompt,project,ids):Desk.RunCodex(prompt)
 }}
}
defineExpose({prepare})
</script>
<template>
 <fieldset :disabled="disabled||loading" class="picker">
  <label class="attach"><StudioIcon name="clip"/>添加附件<input type="file" multiple accept=".txt,.md,.markdown,.csv,.json,.xml,.yaml,.yml,.pdf,.doc,.docx,image/*" @change="choose"></label>
  <small v-if="!projectId">未选择项目，仅支持临时文本，离开后不保留。</small>
  <small v-if="loading" role="status">正在处理附件…</small>
  <div v-for="(file,i) in files" :key="file.id||i" class="file">
   <label><input type="checkbox" v-model="file.selected" :disabled="file.missing&&file.type.startsWith('image/')" @change="changed">
    <img v-if="file.url" :src="file.url" alt="">{{file.name}} · {{file.text?'已提取文本':file.type.startsWith('image/')?'图片（需视觉支持）':'仅文件信息'}}
    <span v-if="file.missing">原件缺失，请重新添加</span>
   </label>
   <button type="button" @click="remove(file)">{{file.id?'从项目删除':'移除'}}</button>
  </div>
  <label v-if="selected.length"><input type="checkbox" v-model="confirmed">确认向当前服务发送勾选的 {{selected.length}} 项资料{{withReview?'，用于本次起草及审议':''}}</label>
  <p v-if="error" role="alert">{{error}} <button v-if="projectId" type="button" @click="load">重新加载</button></p>
 </fieldset>
</template>
<style scoped>
.picker .attach{width:max-content;flex-wrap:nowrap;white-space:nowrap;position:relative;display:inline-flex;gap:6px;font-size:13px;color:#365f59;cursor:pointer;padding:6px 9px;margin:0;border:1px dashed #b4c9c5;border-radius:8px;background:white}
.attach:hover,.attach:focus-within{background:#eaf5f1;border-color:#318675}
.attach input[type=file]{position:absolute;inset:0;opacity:0;margin:0;width:100%;height:100%;cursor:pointer}
.picker .file label{display:flex;align-items:center;gap:6px;margin:4px 0}
.file button,.picker p button{background:none;border:0;color:#9a4938;cursor:pointer}
.picker input[type=checkbox]{margin:0;accent-color:#197765}
.picker{border:0;padding:0;min-width:0;margin:8px 0}
.file,.file label,.picker>label{display:flex;align-items:center;flex-wrap:wrap;gap:8px;overflow-wrap:anywhere}
.file{margin:6px 0;font-size:13px}
.picker input[type=checkbox]{width:auto}
img{width:32px;height:32px;object-fit:contain}
p,span{color:#a04a37}
</style>
