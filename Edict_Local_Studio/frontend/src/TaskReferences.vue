<script setup lang="ts">
import {ref,onBeforeUnmount} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Project,Task,Folder} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{task:Task,project:Project}>()
const file=ref(''),node=ref(''),token=ref(''),result=ref(''),status=ref(''),busy=ref(false)
const design=ref(false)
const summaries=ref<Record<string,string>>({})
let pending:ReturnType<typeof Desk.GitSummary>|undefined
onBeforeUnmount(()=>pending?.cancel())
async function readRepo(f:Folder){
 busy.value=true
 status.value=''
 delete summaries.value[f.id]
 try{
  pending=Desk.GitSummary(props.project.id,f.id,f.revision)
  summaries.value[f.id]=await pending
 }catch(e){status.value=f.name+' · '+String(e)}
 finally{pending=undefined;busy.value=false}
}
function exportDesign(){
 const blob=new Blob(['# '+props.task.title+' · 设计说明\n\n'+result.value+'\n'],{type:'text/markdown;charset=utf-8'})
 const link=document.createElement('a')
 link.href=URL.createObjectURL(blob)
 link.download='Figma-设计说明-'+Date.now()+'.md'
 link.click()
 setTimeout(()=>URL.revokeObjectURL(link.href),1000)
}
async function read(action:()=>Promise<string>,isDesign=false){
 design.value=isDesign
 busy.value=true
 status.value=''
 result.value=''
 try{
  const summary=await action()
  result.value=isDesign?'## 设计来源与节点结构\n\n'+summary+'\n\n## 交互与状态\n\n待补充\n\n## 组件说明\n\n待补充':summary
 }catch(e){status.value=String(e)}
 finally{busy.value=false;token.value=''}
}
async function attach(folder?:Folder){
 busy.value=true
 try{
  const body=folder?'Git · '+folder.name+' · 目录修订 '+folder.revision+'\n'+summaries.value[folder.id]:result.value
  await Desk.RecordActivity(props.task.id,props.task.updatedAt,body)
  if(folder)delete summaries.value[folder.id]
  else result.value=''
  status.value='已关联到任务时间线'
 }catch(e){status.value=String(e)}
 finally{busy.value=false}
}
</script>
<template>
 <details>
  <summary>Git 差异与 Figma 设计引用</summary>
  <fieldset :disabled="busy">
   <p>选择工作树根目录，查看状态、文本差异和近期提交。关联前请删去源码中的密钥等敏感内容。</p>
   <section v-for="f in project.folders" :key="f.id">
    <button class="button secondary small" @click="readRepo(f)">{{summaries[f.id]?'重新读取':'查看差异'}} · {{f.name}}</button>
    <small>{{f.path}}</small>
    <template v-if="summaries[f.id]!==undefined">
     <label>本次差异 · 请先删去敏感内容再关联<textarea v-model="summaries[f.id]" rows="8"></textarea></label>
     <button class="button primary small" :disabled="!summaries[f.id].trim()" @click="attach(f)">关联 {{f.name}} 摘要</button>
     <button class="text-button" @click="delete summaries[f.id]">清除预览</button>
    </template>
   </section>
   <label>Figma 文件 Key<input v-model.trim="file"></label>
   <label>节点 ID<input v-model.trim="node" placeholder="123:456"></label>
   <label>访问令牌（仅本次使用）<input v-model.trim="token" type="password" autocomplete="off"></label>
   <button class="button secondary small" @click="read(()=>Desk.FigmaNode(file,node,token),true)">读取设计节点</button>
   <template v-if="result">
    <label>核对并移除敏感内容后保存，摘要将进入业务备份<textarea v-model="result" rows="7"></textarea></label>
    <button class="button primary small" @click="attach()">关联至当前任务</button>
    <button v-if="design" class="button secondary small" @click="exportDesign">导出设计说明 Markdown</button>
   </template>
   <p role="status">{{status}}</p>
  </fieldset>
  <button v-if="busy && pending" class="button" @click="pending?.cancel()">停止 Git 读取</button>
 </details>
</template>
<style scoped>
details{margin:12px 0;font-size:13px}
summary{cursor:pointer}
fieldset{border:0;padding:0}
button{margin:4px}
</style>
