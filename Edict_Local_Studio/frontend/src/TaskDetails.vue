<script setup lang="ts">
import {computed,ref} from 'vue'
import {EditTask} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Task,Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{task:Task,documents:Document[]}>()
const emit=defineEmits<{(event:'saved'):void}>()
const title=ref(props.task.title)
const description=ref(props.task.description)
const details=ref({...props.task.details})
const designs=computed(()=>props.documents.filter(d=>d.projectId===props.task.projectId && d.kind==='技术设计' && d.status==='confirmed'))
const key=ref(details.value.designId ? details.value.designId+':'+details.value.designVersion : '')
const design=computed(()=>designs.value.find(d=>d.id+':'+d.version===key.value))
const spec=computed(()=>props.documents.find(d=>d.id===props.task.documentId&&d.version===props.task.documentVersion))
const error=ref('')
const busy=ref(false)
async function save(){
 busy.value=true
 try{
  await EditTask(props.task.id,props.task.updatedAt,title.value,description.value,{...details.value,designId:design.value?.id||'',designVersion:design.value?.version||0})
  emit('saved')
 }catch(e){error.value=String(e)}
 finally{busy.value=false}
}
</script>
<template>
 <form @submit.prevent="save">
  <fieldset :disabled="busy || task.status==='done'">
   <label>任务标题<input required v-model.trim="title" maxlength="200"></label>
   <label>说明<textarea v-model="description" rows="3"></textarea></label>
   <div class="fields">
    <label>手动派发<select v-model="details.department"><option value="">未派发</option><option>工程</option><option>质量审核</option><option>内容与文档</option></select></label>
    <label>负责人<input v-model.trim="details.owner" placeholder="派发时填写姓名"></label>
   </div>
   <span>派发须满足开工条件，改派后重新开工验证。仅记录分工，不启动 AI。</span>
   <div class="fields">
    <label>优先级<select v-model="details.priority"><option>标准</option><option>高</option><option>低</option></select></label>
    <label>标签<input v-model.trim="details.tags" placeholder="登录、前端"></label>
    <label>截止日期<input type="date" v-model="details.due"></label>
   </div>
   <label>改动范围<select v-model="details.impact"><option value="">待核对，暂不开工</option><option value="simple">常规改动，不涉及架构、接口、数据结构或迁移</option><option value="design">涉及架构、接口、数据结构或迁移</option></select></label>
   <label>技术设计<select v-model="key"><option value="">{{details.impact==='design'?'开工前须绑定已确认设计':'未绑定'}}</option><option v-for="d in designs" :key="d.id+':'+d.version" :value="d.id+':'+d.version">{{d.title}} · v{{d.version}}</option></select></label>
   <label>影响开工或验收的待决问题<textarea v-model.trim="details.question" placeholder="填写后任务进入阻塞。澄清后清空并保存，再从看板恢复。"></textarea></label>
  </fieldset>
  <details v-for="doc in [spec,design].filter(Boolean)" :key="doc?.id"><summary>{{doc?.title}} · v{{doc?.version}}</summary><pre>{{doc?.body}}</pre></details>
  <p v-if="error" role="alert">{{error}}</p>
  <div v-if="task.status!=='done'" class="modal-actions"><span>修改工作内容或依据后须重新开工并验证。</span><button class="button primary" :disabled="busy">保存任务</button></div>
 </form>
</template>
<style scoped>
fieldset{border:none;padding:0}
.fields{display:grid;grid-template-columns:1fr 2fr 1fr;gap:12px}
.fields label{margin:0}
pre{white-space:pre-wrap;overflow-wrap:anywhere}
details,span,p{font-size:12px;margin:10px 0}
p{color:#a04a37}
</style>
