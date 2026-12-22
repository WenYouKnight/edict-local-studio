<script setup lang="ts">
import {onMounted,onBeforeUnmount,ref} from 'vue'
import {Browser} from '@wailsio/runtime'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{projectId?:string}>()
const emit=defineEmits<{saved:[doc:Document]}>()
const prompt=ref(''),answer=ref(''),error=ref(''),busy=ref(false),saving=ref(false)
let pending:ReturnType<typeof Desk.RunCodex>|undefined
function stop(){
 const request=pending
 pending=undefined
 request?.cancel()
 busy.value=false
}
const setup=ref('')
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
 if(!prompt.value||busy.value||saving.value)return
 error.value=''
 answer.value=''
 busy.value=true
 const request=Desk.RunCodex(prompt.value)
 pending=request
 try{
  const result=await request
  if(pending===request)answer.value=result
 }catch(e){if(pending===request)error.value=String(e)}
 finally{if(pending===request){pending=undefined;busy.value=false}}
}
async function save(){
 if(!props.projectId||saving.value)return
 saving.value=true
 error.value=''
 try{
  const doc=await Desk.CreateDocument(props.projectId,Array.from(prompt.value).slice(0,60).join(''),'需求规格',answer.value)
  answer.value=''
  emit('saved',doc)
 }catch(e){error.value=String(e)}
 finally{saving.value=false}
}
</script>
<template>
 <form class="quick" @submit.prevent="run">
  <div class="row">
   <input aria-label="一句话指令" placeholder="告诉我你要做什么，例如，写一份登录页改版需求" v-model.trim="prompt" :disabled="busy||saving" @input="answer='';error=''" required>
   <button v-if="busy" type="button" class="button secondary" @click="stop">停止</button>
   <button v-else class="button primary" :disabled="!prompt||saving">{{error?'重试':'执行'}}</button>
  </div>
  <small v-if="busy" role="status">正在执行…</small>
  <small v-else-if="setup==='install'">未检测到 CC Switch。<button type="button" class="text-button" @click="install">下载安装 CC Switch</button>，在 Codex 页选择供应商并配置模型。</small>
  <small v-else-if="setup==='configure'">已检测到 CC Switch。请在它的 Codex 页添加供应商、配置模型并启用，切回后自动刷新。</small>
  <small v-else>{{setup==='ready'?'跟随 CC Switch · Codex':'本机 Codex'}} · 只处理输入文本，开发任务先起草需求</small>
  <p v-if="error" role="alert">{{error}}</p>
  <template v-if="answer">
   <pre>{{answer}}</pre>
   <button v-if="projectId" type="button" class="button secondary" :disabled="saving" @click="save">保存为需求草稿</button>
  </template>
 </form>
</template>
<style scoped>
.quick{padding:16px;background:white;border:1px solid #dee5ec;border-radius:12px;margin-bottom:18px}
.row{display:flex;gap:12px}
input{flex:1;min-width:0;border:none;font-size:15px;padding:8px}
small{display:block;color:#657586;margin:6px 8px 0}
pre,p{white-space:pre-wrap;overflow-wrap:anywhere;max-height:40vh;overflow:auto;line-height:1.6}
p{color:#a04a37}
</style>
