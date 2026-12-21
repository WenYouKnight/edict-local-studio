<script setup lang="ts">
import {ref} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
defineProps<{projectId?:string}>()
const emit=defineEmits<{changed:[]}>()
const approvals=ref<string[]>([])
const name=ref(''), message=ref(''), busy=ref(false)
async function run(action:()=>Promise<string|void>){
 busy.value=true
 try{
  const result=await action()
  message.value=result??'已导入项目副本'
  if(result===undefined)emit('changed')
 }catch(e){message.value=String(e)}
 finally{busy.value=false}
}
</script>
<template>
 <fieldset class="report-editor" :disabled="busy">
  <strong>数据与恢复</strong>
  <div>
   <button class="button secondary small" @click="run(()=>Desk.Health())">健康检查</button>
   <button class="button secondary small" @click="run(()=>Desk.ExportData('',true))">导出诊断</button>
   <button class="button secondary small" :disabled="!projectId" @click="run(()=>Desk.ExportData(projectId!,false))">导出当前项目</button>
   <button class="button secondary small" @click="run(()=>Desk.ExportData('',false))">备份全部业务数据</button>
  </div>
  <div><input v-model.trim="name" placeholder="导入后的项目新名称">
   <button class="button secondary small" :disabled="!name" @click="run(()=>Desk.ImportProject(name))">导入项目副本</button>
  </div>
  <div>
   <button class="button secondary small" @click="run(()=>Desk.PrepareData(false))">在安装目录创建并切换副本</button>
   <button class="button secondary small" @click="run(()=>Desk.PrepareData(true))">从完整备份恢复到新目录</button>
  </div>
  <span>业务备份含正文、路径和已入库的连线，不含模型密钥、项目源码及浏览器本地设置。切换目录后需重启，原库保留。</span>
  <details><summary>外部连接与命令授权记录</summary>
    <p>授权只对当次操作有效。AI 协作页可停止请求、移除模型。流程分析记录在业务流程图页。</p>
    <button class="button secondary small" @click="run(async()=>{approvals=await Desk.Approvals();return '已读取最近 '+approvals.length+' 条决定'})">查看最近 100 条</button>
    <p v-for="(item,i) in approvals" :key="i">{{item}}</p>
  </details>
  <strong role="status">{{message}}</strong>
 </fieldset>
</template>
<style scoped>
fieldset{font-size:13px;margin:12px 0;overflow-wrap:anywhere}
button,input{margin:3px;padding:8px}
</style>
