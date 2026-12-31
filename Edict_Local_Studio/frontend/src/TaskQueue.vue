<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import type {Task} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
import {projectQueue, queueLabels, type QueueGroup} from './taskQueue'
import {nextStep} from './taskStart'

const props=defineProps<{tasks:Task[],projectId:string,failedIds:string[]}>()
defineEmits<{open:[task:Task],history:[task:Task],board:[],create:[]}>()
const queue=computed(()=>projectQueue(props.tasks,props.projectId))
const filter=ref<QueueGroup|null>(null)
const limit=ref(5)
watch(filter,()=>{limit.value=5})
const rows=computed(()=>filter.value?queue.value.groups[filter.value]:queue.value.all)
function action(task:Task) {
  if(task.status==='blocked')return '查看阻塞'
  if(task.status==='review')return '验证与验收'
  if(task.status==='in_progress')return props.failedIds.includes(task.id)?'检查并重试':'编码并测试'
  return nextStep(!!task.documentId,task.details)||'查看任务'
}
</script>
<template>
 <section class="queue" aria-label="当前项目待办">
  <header>
   <h2>项目待办 <small>{{queue.all.length}} 项未完成</small></h2>
   <div class="completion" v-if="queue.total">
    <progress :value="queue.done" :max="queue.total" aria-label="项目验收进度"></progress>
    已验收 {{queue.done}} / {{queue.total}}
   </div>
   <button class="text-button" @click="$emit('board')">打开看板 →</button>
  </header>
  <div class="groups">
   <button v-for="(label,key) in queueLabels" :key="key" :aria-pressed="filter===key"
     @click="filter=filter===key?null:key">
    <i :class="key"></i>{{label}} <strong>{{queue.groups[key].length}}</strong>
   </button>
  </div>
  <div v-for="task in rows.slice(0,limit)" :key="task.id" class="item">
   <div class="info">
    <b>{{task.title}}</b>
    <small v-if="task.status==='blocked'">{{task.details.question||'任务已阻塞，请核对开工条件'}}</small>
    <small v-if="failedIds.includes(task.id)&&task.status==='in_progress'">本次会话上次执行未完成，请核对目录和执行记录</small>
   </div>
   <small>{{task.details.owner}} {{task.details.due?'截止 '+task.details.due:''}}</small>
   <button class="text-button" v-if="task.status==='in_progress'" @click="$emit('history',task)">时间线</button>
   <button class="button secondary small" @click="$emit('open',task)">{{action(task)}}</button>
  </div>
  <footer v-if="!rows.length">
   {{filter?'此分组暂无任务':queue.total?'所有任务均已验收':'项目还没有任务'}}
   <button class="text-button" v-if="!filter" @click="$emit('create')">＋ 新建任务</button>
  </footer>
  <footer v-if="filter||rows.length>limit">
   <button v-if="filter" class="text-button" @click="filter=null">全部待办</button>
   <button v-if="rows.length>limit" class="text-button" @click="limit+=5">再看 {{Math.min(5,rows.length-limit)}} 项</button>
  </footer>
 </section>
</template>
<style scoped>
.queue{border:1px solid #e6e9e6;background:#fff;border-radius:16px;padding:20px 22px;box-shadow:0 4px 16px #20345506}
header,.item,.completion,footer,h2,.groups button{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
h2{font-size:17px;margin:0 auto 0 0}
small,.completion,footer{color:#65736d;font-size:12px;font-weight:400}
progress{width:96px;height:8px;accent-color:#347659}
.groups{display:grid;grid-template-columns:repeat(4,1fr);gap:8px;margin:16px 0 8px}
.groups button{background:#f6f8f6;border:1px solid transparent;border-radius:11px;cursor:pointer;padding:14px;color:#344856;gap:8px;font-size:13px}
.groups button:nth-child(1){background:#fff1ed;color:#984631}
.groups button:nth-child(2){background:#fff7e4;color:#855912}
.groups button:nth-child(3){background:#e8f6f1;color:#176551}
.groups button:nth-child(4){background:#f0f1ff;color:#555391}
.groups button:hover,.groups button[aria-pressed=true]{border-color:currentColor}
.groups button[aria-pressed=true]{box-shadow:inset 0 0 0 1px currentColor}
i{height:7px;width:7px;border-radius:50%;background:#8e9b98}
.blocked{background:#bd5849}.review{background:#cb8d27}.in_progress{background:#367559}
strong{font-size:22px;margin-left:auto}
.item{border-bottom:1px solid #eef0ee;padding:11px 0}
.item:last-child{border:none}
.info{flex:1 1 160px;min-width:0;font-size:13px;overflow-wrap:anywhere}
.info small{display:block;margin-top:4px;color:#99532e}
footer{justify-content:center;padding-top:10px}
@media(max-width:980px){.groups{grid-template-columns:repeat(2,1fr)}}
</style>
