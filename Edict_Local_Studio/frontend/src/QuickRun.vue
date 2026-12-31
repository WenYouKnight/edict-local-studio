<script setup lang="ts">
import StudioIcon from './StudioIcon.vue'
import {computed,onMounted,onBeforeUnmount,ref,watch} from 'vue'
import {developmentPrompt,suggestsDevelopment} from './taskStart'
import {Browser} from '@wailsio/runtime'
import AttachmentPicker from './AttachmentPicker.vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{projectId?:string,projectName?:string,hasSpec:boolean}>()
const emit=defineEmits<{saved:[doc:Document],develop:[goal:string,doc?:Document]}>()
const prompt=ref(''),answer=ref<string|null>(null),error=ref(''),busy=ref(false),saving=ref(false),reviewText=ref(''),reviewPassed=ref(false)
const picker=ref<InstanceType<typeof AttachmentPicker>|null>(null)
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
onMounted(()=>{
 refreshSetup()
 window.addEventListener('focus',refreshSetup)
})
onBeforeUnmount(()=>{
 window.removeEventListener('focus',refreshSetup)
 stop()
})
async function run(){
 if(!prompt.value||busy.value||saving.value||(coding.value&&!props.projectId))return
 let batch
 try{batch=picker.value!.prepare()}catch(e){error.value=String(e);return}
 error.value=''
 answer.value=null
 reviewText.value='';reviewPassed.value=false
 busy.value=true
 const context=batch.summary?'\n\n用户附加资料：\n'+batch.summary:''
 const request=batch.run((coding.value?developmentPrompt(prompt.value):prompt.value)+context)
 pending=request
 try{
  const result=await request
  if(pending===request)answer.value=result
 }catch(e){if(pending===request)error.value=String(e)}
 finally{if(pending===request){pending=undefined;busy.value=false}}
}
async function save(startDevelopment=false){
 if(!props.projectId||saving.value||!answer.value?.trim())return
 saving.value=true
 error.value=''
 try{
  if(!reviewPassed.value){
   const batch=picker.value!.prepare()
   const review=['你是门下省独立审议官。审议以下 AI 需求草稿是否符合用户目标。',
    '第一行只能写“通过”或“退回”。检查目标一致性、必要性、范围边界、遗漏、冲突和验收可检查性。',
    '不得读取源码，不得替用户做业务决定。','用户目标：'+prompt.value,'需求草稿：'+answer.value,
    '附件摘要：'+batch.summary].join('\n')
   const request=batch.run(review);pending=request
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
   <StudioIcon name="spark"/>
   <select v-model="mode" aria-label="执行方式" :disabled="busy||saving" @change="answer=null;error=''">
    <option value="auto">自动识别</option><option value="code">开发任务</option><option value="text">文本处理</option>
   </select>
   <input aria-label="一句话指令" placeholder="例如，修复购物车数量计算并补充测试" v-model.trim="prompt" :disabled="busy||saving" @input="answer=null;error=''" required>
   <button v-if="busy" type="button" class="button secondary" @click="stop">停止</button>
   <button v-else class="button primary" :disabled="!prompt||saving||(coding&&!projectId)">{{error?'重试':coding?'起草需求':'执行'}}</button>
  </div>
  <div class="quick-tools">
  <small v-if="busy" role="status">正在执行…</small>
  <small v-else-if="setup==='install'">未检测到 CC Switch。<button type="button" class="text-button" @click="install">下载安装 CC Switch</button>，选择并启用要使用的服务。</small>
  <small v-else-if="setup==='configure'">已检测到 CC Switch。请在其中选择并启用要使用的服务，切回后自动刷新。</small>
  <small v-else>{{setupLabel}}</small>
  <AttachmentPicker ref="picker" :project-id="projectId" :disabled="busy||saving" @changed="reviewPassed=false" />
  </div>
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
.quick{padding:13px 16px 6px;background:linear-gradient(115deg,#f1faf7,#fff 48%,#f6f6ff);border:1px solid #d8e6e4;border-radius:16px;margin-bottom:26px;box-shadow:0 4px 15px #213c4806}
.quick:focus-within{border-color:#83b9ad;box-shadow:0 0 0 3px #29877110}
.row{align-items:center;color:#167863}
.row input{background:transparent;outline:none}
.row select{background:#ffffffc9;border-color:#dce7e5}
.quick-tools{display:flex;align-items:center;flex-wrap:wrap;gap:5px 15px;justify-content:space-between}
.quick-tools small{font-size:12px;margin:0}
.quick-tools :deep(.picker){margin:5px 0;max-width:100%}
.row{display:flex;gap:12px}
input{flex:1;min-width:0;border:none;font-size:15px;padding:8px}
select,textarea{border:1px solid #dce5e2;border-radius:7px;background:#fff;padding:8px;color:#36483e;font-size:12px}
textarea{width:100%;resize:vertical;margin:12px 0;line-height:1.65}
small{display:block;color:#657586;margin:6px 8px 0}

pre,p{white-space:pre-wrap;overflow-wrap:anywhere;max-height:40vh;overflow:auto;line-height:1.6}
p{color:#a04a37}
</style>
