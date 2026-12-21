<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import FlowDifferences from './FlowDifferences.vue'
import { AnalyzeFlow, ListFlowHistory, FlowLinks, SaveFlowLinks } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type { FlowHistory } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
import type { FlowStep } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'
import type { Document, Project } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'

const props = defineProps<{ project: Project, documents: Document[] }>()
defineEmits<{(event:'log', summary:string):void}>()
const history = ref<FlowHistory[]>([])
const snapshot = ref<FlowHistory>()
let request: ReturnType<typeof AnalyzeFlow> | undefined
onUnmounted(()=>request?.cancel())
async function loadHistory(){
  try {history.value=await ListFlowHistory(props.project.id)}
  catch(e){warnings.value.push('历史读取失败 · '+String(e))}
}
onMounted(loadHistory)
const specs = computed(() => props.documents.filter(d => d.projectId === props.project.id && ['需求规格','缺陷规格','PRD'].includes(d.kind)))
const version = ref('')
const spec = computed(() => specs.value.find(d => d.id + ':' + d.version === version.value))
const code = ref(!!props.project.folders?.length)
const selected = ref<string[]>([])
const entry = ref('')
const excluded = ref('')
const steps = ref<FlowStep[]>([])
const warnings = ref<string[]>([])
const busy = ref(false)
const active = ref(0)
const time = ref('')
const source = computed(() => code.value ? '代码实现 · ' + entry.value : '需求目标 · ' + (spec.value ? describe(spec.value) : ''))
function describe(d: Document) {
  return d.title + ' v' + d.version + (d.status === 'confirmed' ? ' · 已确认' : ' · 草稿')
}
function clear() {
  snapshot.value = undefined
  steps.value = []
  warnings.value = []
  active.value = 0
  time.value = ''
}
function showSnapshot(item:FlowHistory){
  clear()
  snapshot.value=item
  const summary=JSON.parse(item.summary)
  steps.value=summary.steps ?? []
  warnings.value=summary.warnings ?? []
  time.value=new Date(item.createdAt).toLocaleString()
}
watch([entry, selected, excluded, code], clear)
watch(version,()=>{if(!code.value)clear()})
const behavior = computed(() => {
  const lines: {text:string, line:number}[] = []
  let inside = false
  spec.value?.body.split(/\r?\n/).forEach((raw,i) => {
    const line = raw.trim()
    if (/^#+\s/.test(line)) {
      inside = /^#+\s*(预期行为|用户流程)\s*$/.test(line)
    } else if (inside && line) {
      const text = line.replace(/^(?:[-*+] |\d+[.)、]\s*)/, '').trim()
      if (text) lines.push({text, line:i+1})
    }
  })
  return lines
})
function fromSpec() {
  if (!spec.value || !behavior.value.length) throw Error('请先在所选版本的「预期行为」或「用户流程」中填写步骤。')
  const result:FlowStep[] = []
  for (const {text,line} of behavior.value) {
    const evidence = describe(spec.value) + ' · 第 ' + line + ' 行'
    const branch = text.match(/^(?:如果|若|当)(.+?)(?:，则|，|则)(.+?)(?:[，；。]?否则[，：]?(.+))?[。]?$/)
    if (branch) {
      const parent = result.length
      if (parent+3>100) throw Error('步骤超过 100 条，请拆分场景。')
      result.push({label:'判断 · '+branch[1], evidence, parent:parent-1, condition:''})
      result.push({label:branch[2], evidence, parent, condition:'成立'})
      result.push({label:branch[3] || '待核实 · 未说明其他情况', evidence, parent, condition:'不成立'})
      if (line !== behavior.value.at(-1)?.line) warnings.value.push('判断后的步骤归属待核实，原文见下方。')
      break
    }
    for (const label of text.split(/→|->/).map(x=>x.trim()).filter(Boolean)) {
      result.push({label, evidence, parent:result.length-1, condition:''})
    }
    if (result.length > 100) throw Error('步骤超过 100 条，请拆分场景。')
  }
  if (!result.length) throw Error('未找到有效需求步骤。')
  steps.value = result
}
async function generate() {
  clear()
  busy.value = true
  try {
    if (code.value) {
      request = AnalyzeFlow(props.project.id, entry.value, selected.value, excluded.value.split(/[,，]/))
      const result = await request
      steps.value = result.steps ?? []
      warnings.value = result.warnings ?? []
    } else fromSpec()
    time.value = new Date().toLocaleString()
  } catch (e) { warnings.value = [String(e)] }
  finally { request=undefined; busy.value = false; if(code.value) await loadHistory() }
}

const layout = computed(() => {
  const nodes = steps.value.map(step => ({...step,x:0,y:0}))
  let leaves = 0
  function place(index:number, depth:number) {
    const children = nodes.map((n,i)=>n.parent === index ? i : -1).filter(i=>i>=0)
    children.forEach(i=>place(i,depth+1))
    nodes[index].x = children.length ? (nodes[children[0]].x + nodes[children.at(-1)!].x)/2 : 120 + leaves++ * 240
    nodes[index].y = 24 + depth * 122
  }
  if (nodes.length) place(0,0)
  return {nodes, width: leaves*240, height: Math.max(0,...nodes.map(n=>n.y))+90}
})
type Link = {from:string,to:string,note:string}
const target = ref(-1)
const note = ref('')
const links = ref<Link[]>([])
const storageKey = computed(() => JSON.stringify(['flow',props.project.id,code.value ? [entry.value,...selected.value.slice().sort()] : version.value]))
const identities = ref<string[]>([])
const folders=computed(()=>selected.value.slice().sort())
const scenario=computed(()=>JSON.stringify(code.value?[entry.value,...folders.value]:['',version.value]))
const reviewKey=computed(()=>JSON.stringify(['review:'+entry.value,version.value,...folders.value]))
const canvas=ref<HTMLDivElement>()
function selectStep(index:number){
  active.value=index
  canvas.value?.querySelectorAll('.node')[index]?.scrollIntoView({block:'center',inline:'center'})
}
const saving=ref(false)
function identity(n: FlowStep) {return identities.value[steps.value.indexOf(n)]}
function locate(id:string) {
  const matches = identities.value.map((key,i)=>key===id?i:-1).filter(i=>i>=0)
  return matches.length===1 ? matches[0] : -1
}
watch(steps, async current => {
  target.value = -1
  note.value = ''
  identities.value = []
  links.value = []
  if (!current.length || snapshot.value) return
  const encoder = new TextEncoder()
  const hashes = await Promise.all(current.map(async n => {
    const bytes = encoder.encode(JSON.stringify([n.evidence,n.label,n.condition]))
    const digest = await crypto.subtle.digest('SHA-256',bytes)
    return Array.from(new Uint8Array(digest), b=>b.toString(16).padStart(2,'0')).join('')
  }))
  if (current !== steps.value) return
  try{
    const data=await FlowLinks(props.project.id,scenario.value)
    if(current!==steps.value)return
    const old=localStorage.getItem(storageKey.value)
    links.value=JSON.parse(data||old||'[]')
    identities.value=hashes
    if(!data&&old)await saveLinks(links.value)
  }catch(e){warnings.value.push('未能载入人工连线 · '+String(e))}
})
async function saveLinks(next:Link[]) {
  if(saving.value)return
  saving.value=true
  const current=steps.value
  try{
    await SaveFlowLinks(props.project.id,scenario.value,JSON.stringify(next))
    if(current===steps.value)links.value=next
  }catch(e){warnings.value.push('未能保存人工连线 · '+String(e))}
  finally{saving.value=false}
}
function connect() {
  if (!identities.value.length) return
  const from = identity(steps.value[active.value]), to = identity(steps.value[target.value])
  if (locate(from)<0 || locate(to)<0) { warnings.value.push('存在重复步骤，无法唯一定位。');return }
  saveLinks([...links.value,{from,to,note:note.value.trim()}])
  target.value = -1
  note.value = ''
}
</script>

<template>
  <div class="page-heading compact-heading"><div><div class="eyebrow">{{ project.name }}</div><h1>业务流程图</h1>
    <p>已有实现时从代码入口追踪。尚未实现的场景可按需求版本绘制目标流程。</p></div></div>
  <fieldset class="panel" :disabled="busy">
    <div class="row">
      <label><input type="radio" v-model="code" :value="true"> 已有代码</label>
      <label><input type="radio" v-model="code" :value="false"> 此场景尚无代码，按需求绘制</label>
    </div>
    <template v-if="code">
      <p v-if="!project.folders?.length">请在设置中编辑项目，关联已有文件夹。</p>
      <label class="folder" v-for="f in project.folders" :key="f.id"><input type="checkbox" v-model="selected" :value="f.id+':'+f.revision"> <b>{{ f.name }}</b> {{ f.path }}</label>
      <p>单次只读 Go、go.mod、Vue、JS 和 TS。跳过隐藏项、链接、Go 测试、vendor、node_modules、dist、build、bin、out、target。前端入口支持简单提前返回判断和静态 fetch 或 axios 请求。授权决定与流程位置摘要保存在本机。</p>
      <div class="row"><input v-model.trim="entry" placeholder="入口函数名，如 submitOrder" /><input v-model="excluded" placeholder="排除的文件或目录名，逗号分隔" /></div>
    </template>
    <p v-else>按「预期行为」或「用户流程」中的顺序绘制，每行一步或用 → 分隔。末行可写“若库存充足，则创建订单，否则提示缺货”。</p>
    <div class="row">
      <select v-model="version"><option value="">{{ code ? '可选 · 对照需求原文' : '选择需求版本' }}</option>
        <option v-for="d in specs" :value="d.id+':'+d.version" :key="d.id+':'+d.version">{{ describe(d) }}</option></select>
      <button class="button primary" :disabled="code ? !selected.length || !entry : !spec" @click="generate">{{ busy ? '分析中…' : code ? '申请读取并生成' : '生成目标流程' }}</button>
    </div>
    <p v-if="!code && !specs.length">请先在需求文档中创建需求规格、缺陷规格或 PRD。</p>
  </fieldset>
  <button v-if="busy && code" class="button" @click="request?.cancel()">停止本次分析</button>
  <details class="panel" v-if="history.length"><summary>代码分析历史与单次授权 · 最近 {{history.length}} 次</summary>
    <div v-for="(item,i) in history" :key="i" class="row">
      <button class="text-button" :disabled="busy" @click="showSnapshot(item)">{{ new Date(item.createdAt).toLocaleString() }} · {{item.entry}}</button>
      <span style="white-space:pre-line">{{item.scope}}</span>
    </div>
  </details>
  <div class="notice" v-if="snapshot">历史摘要 · {{snapshot.entry}} · {{time}} · 仅展示位置和步骤类型 <button class="text-button" @click="clear">退出历史</button></div>
  <div class="notice" v-if="warnings.length"><div v-for="w in warnings" :key="w">{{ w }}</div></div>
  <section class="panel" v-if="steps.length">
    <div v-if="!snapshot" class="row"><b>{{ source }}</b><span>{{ warnings.length ? '部分可用 · ' : '' }}{{ time }}</span>
      <button class="text-button" @click="$emit('log','梳理业务流程「'+source+'」，共 '+steps.length+' 个节点'+(warnings.length?'，仍有待核实项':''))">记入工作记录</button>
    </div>
    <div class="canvas" ref="canvas">
      <svg :width="layout.width" :height="layout.height" role="group" aria-label="业务流程图">
        <defs><marker id="arrow" markerWidth="7" markerHeight="7" refX="6" refY="3" orient="auto"><path d="M0 0 L6 3 L0 6Z" fill="#69988b"/></marker></defs>
        <template v-for="(n,i) in layout.nodes" :key="i">
          <g v-if="n.parent>=0">
            <path :d="`M${layout.nodes[n.parent].x} ${n.y-58} V${n.y-38} H${n.x} V${n.y-2}`" fill="none" stroke="#69988b" stroke-width="1.6" marker-end="url(#arrow)"/>
            <text :x="n.x+9" :y="n.y-15" fill="#376957" font-size="12">{{ n.condition }}</text>
          </g>
          <foreignObject :x="n.x-99" :y="n.y" width="198" height="64">
            <button class="node" :class="{decision:n.label.startsWith('判断'),current:i===active}" @click="active=i" :title="n.label">{{ n.label }}</button>
          </foreignObject>
        </template>
        <template v-for="(l,i) in links" :key="'link'+i">
          <path v-if="locate(l.from)>=0 && locate(l.to)>=0" :d="`M${layout.nodes[locate(l.from)].x+99} ${layout.nodes[locate(l.from)].y+32} h14 V${layout.nodes[locate(l.to)].y+32} H${layout.nodes[locate(l.to)].x+99}`" stroke="#9365b2" stroke-dasharray="5 3" fill="none" marker-end="url(#arrow)"><title>{{ l.note }}</title></path>
        </template>
      </svg>
    </div>
    <div class="detail"><b>{{ steps[active].label }}</b><p>依据 · {{ steps[active].evidence }}</p></div>
    <div v-if="!snapshot" class="row"><select v-model="target"><option :value="-1">从选中步骤连接到…</option><option v-for="(n,i) in steps" :key="i" :value="i" :disabled="i===active">{{ i+1 }} · {{ n.label }}</option></select>
      <input v-model="note" placeholder="分支条件或关联资料" /><button class="button" :disabled="target<0 || target===active || !note.trim()" @click="connect">人工连线</button></div>
    <div v-for="(l,i) in links" :key="i" class="manual">人工 · {{ locate(l.from)<0 || locate(l.to)<0 ? '端点失效，请重新关联' : steps[locate(l.from)].label+' → '+steps[locate(l.to)].label }} · {{ l.note }}
      <button class="text-button" @click="saveLinks(links.filter((_,j)=>j!==i))">移除</button></div>
  </section>
  <section class="panel" v-if="spec && !snapshot"><b>{{ code ? '需求对照' : '需求原文' }} · {{ describe(spec) }}</b>
    <p v-if="!behavior.length">该版本缺少「预期行为」或「用户流程」条目，请先补充需求。</p>
    <FlowDifferences v-if="code && identities.length" :key="reviewKey" :project="project.id" :scenario="reviewKey"
      :title="describe(spec)" :lines="behavior" :steps="steps" :hashes="identities" :active="active"
      @select="selectStep" @log="$emit('log',$event)" />
    <p v-for="item in behavior" :key="item.line">{{ item.line }} · {{ item.text }}</p></section>
</template>

<style scoped>
.panel,.notice{margin:0 0 16px;padding:18px;border:1px solid var(--line);border-radius:12px;background:white;font-size:13px;overflow-wrap:anywhere;min-width:0}
.row{display:flex;align-items:center;gap:14px;flex-wrap:wrap;margin:8px 0}
.row span,p{color:#657082;font-size:12px;line-height:1.7}
.folder{display:block;padding:5px 0;color:#586174}
input{accent-color:var(--green)}
.row>input,select{flex:1;min-width:180px;max-width:100%;padding:10px;border:1px solid #dfe4e8;border-radius:7px;background:white}
.notice{background:#fff5de;color:#845514;line-height:1.8}
.canvas{overflow:auto;max-height:55vh;background:radial-gradient(#dee5e5 1px,transparent 1px) 0 0/16px 16px,#f8fafb;border-radius:9px}
svg{display:block;margin:auto}
.node{width:100%;height:100%;background:white;border:1px solid #9dbcb2;border-radius:11px;cursor:pointer;overflow:hidden;padding:7px;overflow-wrap:anywhere}
.decision{background:#fff5de;border-color:#dcaf56}
.current{border:2px solid var(--green);background:var(--green-pale)}
.detail{margin:14px 0}
.manual{color:#794b96;margin-top:8px}
</style>
