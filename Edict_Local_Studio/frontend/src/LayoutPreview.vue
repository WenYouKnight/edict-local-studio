<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import type {Document,Folder} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
import {clientFolder} from './layout'
type Page={title:string,layout:string,fields?:string[],columns?:string[],actions:string[],note?:string}
const props=defineProps<{history:Document[],folders:Folder[],running:boolean}>()
defineEmits<{generate:[folders:string[],feedback:string],approve:[doc:Document]}>()
const clients=computed(()=>props.folders.filter(clientFolder))
const selected=ref(clients.value.map(f=>f.id+':'+f.revision))
const feedback=ref(''),index=ref(0),tab=ref(0),action=ref('')
const preview=computed(()=>props.history[index.value])
const pages=computed<Page[]>(()=>{
 try{return JSON.parse(preview.value.body).pages||[]}catch{return []}
})
const page=computed(()=>pages.value[tab.value])
watch(()=>props.history[0]?.version,()=>{index.value=0;feedback.value='';tab.value=0;action.value=''})
watch(index,()=>{tab.value=0;action.value=''})
watch(tab,()=>action.value='')
</script>
<template>
<section class="layout-panel">
 <header><b>页面布局</b><span>{{history[0]?.status==='confirmed'?'已确认':history.length?'待确认':'待生成'}}</span>
 <select v-if="history.length" v-model="index" aria-label="原型版本"><option v-for="(doc,i) in history" :value="i">v{{doc.version}} · {{i?'历史':'最新'}}</option></select></header>
 <div v-if="page" class="canvas" :key="preview.version+':'+tab">
  <nav><button type="button" v-for="(p,i) in pages" :aria-pressed="i===tab" @click="tab=i">{{p.title}}</button></nav>
  <div class="sample" :class="page.layout">
   <label v-for="field in page.fields">{{field}}<input :placeholder="'填写'+field"></label>
   <button type="button" v-for="a in page.actions" @click="action=a">{{a}}</button>
  </div>
  <div v-if="page.layout==='cards'" class="tiles"><div v-for="col in page.columns">{{col}}<strong>—</strong></div></div>
  <table v-else-if="page.columns?.length"><thead><tr><th v-for="col in page.columns">{{col}}</th></tr></thead>
   <tbody><tr v-for="n in 2"><td v-for="col in page.columns">{{col}} {{n}}</td></tr></tbody></table>
  <aside v-if="action"><b>{{action}} · 交互演示</b><button type="button" @click="action=''">关闭</button></aside>
  <p>{{page.note}}</p>
 </div>
 <p v-if="!clients.length">请先在项目设置中关联前端目录，同仓项目可把目录用途设为“全栈”。</p>
 <template v-else>
  <label v-for="f in clients" class="folder"><input type="checkbox" v-model="selected" :value="f.id+':'+f.revision">{{f.name}} · {{f.role}}</label>
  <textarea v-model="feedback" rows="2" placeholder="设计或修改意见，例如查询条件放一行，新建用抽屉"></textarea>
  <footer><button type="button" class="button secondary small" :disabled="running||!selected.length||!!index" @click="$emit('generate',selected,feedback)">{{running?'后台生成中…':history.length?'按意见重新生成':'AI 生成原型'}}</button>
  <button v-if="page&&!index&&preview.status==='draft'" type="button" class="button primary small" :disabled="running" @click="$emit('approve',preview)">确认页面布局</button></footer>
  <p>原型仅作演示，按钮不会提交数据。重新生成后须再次确认。</p>
 </template>
</section>
</template>
<style scoped>
.layout-panel{padding:16px;background:#f5f7fc;border:1px solid #dbe3ef;border-radius:14px;font-size:13px;overflow-wrap:anywhere}
header,footer,nav,.sample,.folder,aside{display:flex;align-items:center;gap:9px;flex-wrap:wrap}
header span{color:#365ac8}header select{margin-left:auto;width:auto}
.canvas{padding:14px;background:white;border-radius:10px;overflow:auto;margin:12px 0}
.canvas button{background:#edf1fa;border:0;border-radius:7px;color:#305290;padding:7px 12px}
.canvas button[aria-pressed=true],.sample button:first-of-type{background:#365ac8;color:white}
.sample{align-items:end;margin:12px 0}.sample label{margin:0;flex:1 1 115px}.form label{flex-basis:100%}
.folder input{width:auto}table{width:100%;border-collapse:collapse}td,th{padding:8px;text-align:left;white-space:nowrap;border-bottom:1px solid #eee}th,aside,.tiles div{background:#f4f8fd}aside{padding:14px;justify-content:space-between}
.tiles{display:grid;grid-template-columns:repeat(2,1fr);gap:8px}.tiles div{padding:12px}.tiles strong{display:block}p{color:#596981;line-height:1.6}footer{margin-top:8px}
</style>
