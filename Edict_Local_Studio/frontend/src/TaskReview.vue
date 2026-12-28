<script setup lang="ts">
import {ref,onMounted,computed,watch} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {Task,Review,Document} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
const props=defineProps<{task:Task,documents:Document[],initialItem?:number}>()
const emit=defineEmits<{(event:'saved'):void,(event:'configured',index:number):void,(event:'run',task:Task):void}>()
const initial=props.initialItem
const data=ref<Review>()
const detail=ref('')
const artifact=ref('')
const criterion=ref(1)
const busy=ref(false)
const command=ref('')
const failedOnly=ref(false)
const changed=computed(()=>command.value.trim()!==(data.value?.commands[criterion.value-1]||''))
const events=computed(()=>data.value?.history.filter(e=>!failedOnly.value || e.kind==='fail' || ['test_result_fail','test_result_partial','test_result_not_run'].includes(e.kind)))
watch(criterion,()=>{command.value=data.value?.commands[criterion.value-1]||''})
const error=ref('')
const labels:Record<string,string>={test_command:'测试命令配置',pass:'手动通过',fail:'手动未通过',test_result_pass:'自动测试通过（待人工验收）',test_result_fail:'自动测试失败（待人工核对）',test_result_partial:'自动测试部分通过（待人工核对）',test_result_not_run:'自动测试未执行（待人工核对）',binding:'任务依据变更',edit:'编辑任务',needs_info:'待整理',ready:'待办',in_progress:'开工',review:'待验收',blocked:'阻塞',done:'验收完成'}
onMounted(async()=>{
 try{
  data.value=await Desk.TaskReview(props.task.id)
  artifact.value=data.value.artifact
  criterion.value=initial && initial<=data.value.criteria.length ? initial : Math.max(1,data.value.results.findIndex(x=>x!=='pass')+1)
  command.value=data.value.commands[criterion.value-1]||''
 }catch(e){error.value=String(e)}
})
async function configure(){
 busy.value=true
 try{
  await Desk.SetTestCommand(props.task.id,props.task.updatedAt,criterion.value,command.value)
  emit('configured',criterion.value)
 }catch(e){error.value=String(e)}
 finally{busy.value=false}
}
async function save(passed:boolean){
 busy.value=true
 try{
  await Desk.RecordVerification(props.task.id,props.task.updatedAt,criterion.value,artifact.value,detail.value,passed)
  emit('saved')
 }catch(e){error.value=String(e)}
 finally{busy.value=false}
}
</script>
<template>
 <p v-if="error" role="alert">{{ error }}</p>
 <div v-if="data" class="review">
   <h3>{{task.title}} · 验收证据</h3>
   <p>当前规格 v{{task.documentVersion || '未绑定'}} · 每行一项。重新开工、更换规格或产物版本后，需重新验证全部条目。</p>
   <ol><li v-for="(item,i) in data.criteria" :key="i">{{item}} · <b>{{labels[data.results[i]] || '待验证'}}</b></li></ol>
   <p v-if="!data.criteria.length">请先在看板绑定已确认的规格和验收条目。</p>
   <p v-else-if="!['in_progress','review'].includes(task.status)">当前仅可查看历史。任务进行中或待验收时可配置命令和记录结果。</p>
   <fieldset v-if="['in_progress','review'].includes(task.status) && data.criteria.length" :disabled="busy">
    <select v-model="criterion" :disabled="changed || !!detail.trim()" aria-label="验收条目"><option v-for="(item,i) in data.criteria" :key="i" :value="i+1">{{i+1}}. {{item}}</option></select>
    <label>测试命令（可选）<input v-model="command" :disabled="!!detail.trim()" maxlength="2000" placeholder="例如 go test ./..."></label>
    <button class="button" :disabled="!changed" @click="configure">{{command.trim()?'保存命令':'清空命令'}}</button>
    <button class="button" v-if="changed" @click="command=data.commands[criterion-1]">撤销编辑</button>
    <button v-if="task.status==='in_progress'" class="button secondary" :disabled="changed||!!detail.trim()" @click="emit('run',task)">选择工作区并测试</button>
    <p>进行中的任务可运行离线 Go WASI 测试。自定义命令仅供记录，不会自动执行。请核对时间线后逐条补录验收证据，勿填写密钥。</p>
    <h3>手动验证结果</h3>
    <input :disabled="changed" v-model.trim="artifact" placeholder="产物版本，例如提交号或构建编号">
    <textarea v-model.trim="detail" :disabled="changed" :placeholder="changed?'请先保存或撤销命令修改':'实际验证过程、结果和依据'" rows="3"></textarea>
    <button class="button primary" :disabled="!detail||!artifact" @click="save(true)">记录通过</button>
    <button class="button" :disabled="!detail||!artifact" @click="save(false)">记录未通过</button>
   </fieldset>
   <h3>任务时间线</h3>
   <label><input type="checkbox" v-model="failedOnly"> 仅看历史失败证据</label>
   <p v-if="failedOnly && !events?.length">没有失败记录。</p>
   <p v-for="(e,i) in events" :key="i">{{new Date(e.createdAt).toLocaleString()}} · {{labels[e.kind]||'协作活动'}}
     <span v-if="e.version"> · {{documents.find(d=>d.id===e.documentId)?.title}} v{{e.version}}</span>
     <span v-if="e.criterion"> · 第 {{e.criterion}} 项</span><span v-if="e.artifact"> · {{e.artifact}}</span><br>{{e.detail || (e.kind==='test_command'?'已清空':'')}}</p>
 </div>
</template>
<style scoped>
.review{font-size:13px;overflow-wrap:anywhere;line-height:1.7}
fieldset{border:0;padding:0}
select,input:not([type=checkbox]),textarea{width:100%;margin-bottom:10px;padding:9px;border:1px solid #dfe4e8;border-radius:6px}
p{color:#5d6874;white-space:pre-wrap}
</style>
