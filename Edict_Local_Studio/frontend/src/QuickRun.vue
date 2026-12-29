<script setup lang="ts">
import {computed,onMounted,onBeforeUnmount,ref,watch} from 'vue'
import {developmentPrompt,suggestsDevelopment} from './taskStart'
import {Browser} from '@wailsio/runtime'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{projectId?:string,projectName?:string,hasSpec:boolean}>()
const emit=defineEmits<{saved:[doc:Document],develop:[goal:string,doc?:Document]}>()
const prompt=ref(''),answer=ref<string|null>(null),error=ref(''),busy=ref(false),saving=ref(false)
const mode=ref('auto')
const coding=computed(()=>mode.value==='code'||(mode.value==='auto'&&suggestsDevelopment(prompt.value)))
let pending:ReturnType<typeof Desk.RunCodex>|undefined
watch(()=>props.projectId,(_,previous)=>{
 stop()
 answer.value=null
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
 error.value=''
 answer.value=null
 busy.value=true
 const request=Desk.RunCodex(coding.value?developmentPrompt(prompt.value):prompt.value)
 pending=request
 try{
  const result=await request
  if(pending===request)answer.value=result
 }catch(e){if(pending===request)error.value=String(e)}
 finally{if(pending===request){pending=undefined;busy.value=false}}
}
async function save(dispatch=false){
 if(!props.projectId||saving.value||!answer.value?.trim())return
 saving.value=true
 error.value=''
 try{
  const doc=await Desk.CreateDocument(props.projectId,Array.from(prompt.value).slice(0,60).join(''),'需求规格',answer.value)
  if(doc.projectId!==props.projectId)return
  answer.value=null
  if(dispatch)emit('develop',prompt.value,doc)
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
  <small v-if="coding">{{projectId?projectName+' · 确认需求后可派发开发，读写前另行授权':'请先选择项目再派发开发任务'}}
   <button v-if="hasSpec" type="button" class="text-button" :disabled="!prompt||busy||saving" @click="emit('develop',prompt)">直接选已有需求</button>
  </small>
  <p v-if="error" role="alert">{{error}}</p>
  <template v-if="answer!==null">
   <textarea v-if="coding" v-model="answer" :disabled="saving" aria-label="编辑需求草稿" rows="11"></textarea>
   <pre v-else>{{answer}}</pre>
   <button v-if="projectId&&coding" type="button" class="button primary" :disabled="saving||!answer.trim()" @click="save(true)">保存并核对开工条件</button>
   <button v-if="projectId" type="button" class="button secondary" :disabled="saving||!answer.trim()" @click="save()">保存为需求草稿</button>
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
pre,p{white-space:pre-wrap;overflow-wrap:anywhere;max-height:40vh;overflow:auto;line-height:1.6}
p{color:#a04a37}
</style>
