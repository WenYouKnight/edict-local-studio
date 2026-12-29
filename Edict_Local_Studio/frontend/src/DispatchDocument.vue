<script setup lang="ts">
import {ref,onMounted,onBeforeUnmount} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Model} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'
import type {Project,Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{project:Project,title:string,description:string,outline:string}>()
const emit=defineEmits<{close:[],saved:[doc:Document],configure:[]}>()
const models=ref<Model[]>([]),index=ref(-1),busy=ref(false),error=ref(''),ready=ref(false)
const name=ref(props.title || props.project.name+' · 需求规格')
const brief=ref(props.description || props.title || '')
const showAdvanced=ref(false)
const prompt=ref(['请作为产品经理，按下列章节补写已有项目的需求规格。仅依据提供的资料，未核实的行为单列为[待决策]，不得声称已检查源码。',props.outline,
 props.project.name,props.project.goal,props.project.description,props.project.techStack,props.project.constraints,props.title,props.description].filter(Boolean).join('\n'))
const body=ref('')
const editing=ref(false),requesting=ref(false)
let pending:ReturnType<typeof Desk.AskModel>|undefined
function stop(){
 pending?.cancel()
 pending=undefined
}
let active=true
async function reloadModels(){
 try{models.value=await Desk.Models();index.value=-1}
 catch(e){error.value=String(e)}
 finally{ready.value=true}
}
defineExpose({reloadModels})
onMounted(reloadModels)
onBeforeUnmount(()=>{active=false;stop()})
async function submit(){
 if(busy.value)return
 busy.value=true
 error.value=''
 try{
   if(!brief.value.trim())throw Error('请先用一句话说明要做什么')
   prompt.value=['请作为产品经理，按下列章节补写已有项目的需求规格。仅依据提供的资料，未核实的行为单列为[待决策]，不得声称已检查源码。',props.outline,
    props.project.name,props.project.goal,props.project.description,props.project.techStack,props.project.constraints,brief.value].filter(Boolean).join('\n')
  if(!editing.value){
   if(index.value>=0&&!models.value[index.value])throw Error('请选择文本模型或手写草稿')
   const step={version:0,role:'产品经理',goal:'补写需求规格',stage:'文本建议',dependency:0}
   requesting.value=true
   pending=index.value<0?Desk.RunCodex(prompt.value):Desk.AskModel(models.value[index.value],'','',step,prompt.value)
   const result=await pending
   if(!pending||!active)return
   requesting.value=false
   pending=undefined
   if(!result.trim())throw Error('模型未返回正文')
   body.value=result
   editing.value=true
  }
  if(!active)return
  if(!body.value.trim()||body.value.trim()===props.outline.trim())throw Error('请先填写需求正文')
  const doc=await Desk.CreateDocument(props.project.id,name.value,'需求规格',body.value)
  if(active)emit('saved',doc)
 }catch(e){error.value=String(e)}
 finally{pending=undefined;requesting.value=false;busy.value=false}
}
</script>
<template>
 <div class="modal-backdrop">
  <form class="modal-card document-modal" @submit.prevent="submit">
   <div class="modal-header"><h2>派发需求文档 · 产品经理</h2><button type="button" class="close-button" :disabled="busy" @click="emit('close')">×</button></div>
   <fieldset :disabled="busy">
    <label>文档标题<input v-model.trim="name" required></label>
    <label v-if="!editing">一句话描述<textarea rows="4" v-model.trim="brief" required placeholder="例如：增加一个可以导出周报的功能"></textarea></label>
    <button v-if="!editing" type="button" class="text-button" @click="showAdvanced=!showAdvanced">{{showAdvanced?'收起高级选项':'高级选项'}}</button>
    <div v-if="showAdvanced && !editing">
     <label v-if="models.length">执行模型<select v-model="index"><option :value="-1">跟随 CC Switch 当前服务</option><option v-for="(m,i) in models" :key="m.provider" :value="i">{{m.provider}} · {{m.name}}</option></select></label>
     <label>发送预览 · 未读取项目文件<textarea rows="7" v-model.trim="prompt" required></textarea></label>
    </div>
    <label v-else>待保存正文<textarea rows="10" v-model="body"></textarea></label>
   </fieldset>
   <p v-if="error" role="alert">{{error}}</p>
   <div class="modal-actions">
    <button v-if="!busy && !editing" type="button" class="button secondary" @click="editing=true;body=outline;error=''">手写草稿</button>
    <button v-if="requesting" type="button" class="button secondary" @click="stop">停止请求</button>
    <button v-if="error && !busy && !editing" type="button" class="text-button" @click="emit('configure')">其他服务</button>
    <button v-if="!requesting" class="button primary" :disabled="busy||!ready">{{editing?'保存草稿':'授权派发并保存草稿'}}</button>
   </div>
  </form>
 </div>
</template>
<style scoped>
fieldset{border:0;padding:0;min-width:0}p{color:#a04a37}
</style>
