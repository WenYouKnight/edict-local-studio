<script setup lang="ts">
import {layouts,clientFolder} from './layout'
import StudioIcon from './StudioIcon.vue'
import { computed, nextTick, onMounted, ref } from 'vue'
import TaskQueue from './TaskQueue.vue'
import {projectQueue} from './taskQueue'
import {Events} from '@wailsio/runtime'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type { Document, Folder, Project, Task, WorkLog, WeeklyReport } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
import type { TechStackSummary } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'

import BusinessFlow from './BusinessFlow.vue'
import TaskReview from './TaskReview.vue'
import TaskDetails from './TaskDetails.vue'
import DispatchDocument from './DispatchDocument.vue'
import Tickets from './Tickets.vue'
import Agents from './Agents.vue'
import QuickRun from './QuickRun.vue'
import DataSettings from './DataSettings.vue'
import ProjectSchedule from './ProjectSchedule.vue'
import TaskReferences from './TaskReferences.vue'
const codex=ref('')
const checkingDocument=ref<Document|null>(null)
const ticketSource=ref<WorkLog|null>(null)
import {Task as TaskModel} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'
import {nextStep,restoreWorkspaceModes,workspaceSelection} from './taskStart'
const editingTask=ref<Task|null>(null)
const executing=ref<Task|null>(null)
const runModes=ref<Record<string,string>>({}),runGoal=ref(''),runReport=ref(''),runningCode=ref(false)
const lastRunModes=ref<Record<string,Record<string,string>>>({})
const runSelection=computed(()=>workspaceSelection(runModes.value))
const repair=ref(false)
const runStages=ref<string[]>([])
const interrupted=ref(new Map<string,{version:string,stage:string,testOnly:boolean}>())
const failedIds=computed(()=>tasks.value.filter(t=>interrupted.value.has(t.id)&&interrupted.value.get(t.id)?.version===t.updatedAt).map(t=>t.id))
const previousAttempt=computed(()=>executing.value&&failedIds.value.includes(executing.value.id)?interrupted.value.get(executing.value.id):undefined)
const techStacks=ref<Record<string,TechStackSummary>>({})
const scanningTech=ref(false)
const reviewRevision=ref(0)
const hasSpec=computed(()=>documents.value.some(d=>d.status==='confirmed'&&['需求规格','缺陷规格'].includes(d.kind)))
function openRun(task:Task){
  reviewing.value=null
  executing.value=task
  const folders=selectedProject.value?.folders??[]
  const keys=folders.map(f=>f.id+':'+f.revision)
  runModes.value=restoreWorkspaceModes(keys,lastRunModes.value[task.projectId+':'+task.id],folders.length===1)
  const spec=documents.value.find(d=>d.id===task.documentId&&d.version===task.documentVersion)
  const ui=spec&&layouts(documents.value,spec)[0]
  for(const f of folders){
    if(clientFolder(f)&&!ui&&!/全栈|^fullstack$/i.test(f.role))runModes.value[f.id+':'+f.revision]=''
  }
  repair.value=false
  runGoal.value=''
  runReport.value=''
  runStages.value=[]
  techStacks.value={}
  scanningTech.value=false
}
async function scanTechStacks(){
  const project=selectedProject.value
  if(!project||scanningTech.value)return
  const selected=project.folders.filter(folder=>runModes.value[folder.id+':'+folder.revision])
  if(!selected.length)return
  scanningTech.value=true
  try {
    const summaries=await Desk.WorkspaceTechStacks(project.id,selected.map(folder=>folder.id+':'+folder.revision))
    for(const summary of summaries) techStacks.value[summary.FolderID+':'+summary.Revision]=summary
  } catch(e) { runReport.value=String(e) }
  finally { scanningTech.value=false }
}
async function runCode(testOnly:boolean){
  const task=executing.value
  const {writable,readOnly}=runSelection.value
  if(!task||scanningTech.value||task.projectId!==selectedProject.value?.id||runningCode.value||(!writable.length&&(!testOnly||!readOnly.length)))return
  lastRunModes.value[task.projectId+':'+task.id]={...runModes.value}
  runningCode.value=true
  runStages.value=['等待本次授权']
  runReport.value=''
  const off=Events.On('development-progress',event=>{
    if(typeof event.data==='string'&&event.data!==runStages.value.at(-1))runStages.value.push(event.data)
  })
  try{
    runReport.value=await Desk.RunDevelopment(task.id,task.updatedAt,writable,readOnly,runGoal.value,testOnly,!testOnly&&repair.value)
    interrupted.value.delete(task.id)
  }catch(e){
    runReport.value=String(e)
    interrupted.value.set(task.id,{version:task.updatedAt,stage:runStages.value.at(-1)??'',testOnly})
  }finally{
    off()
    repair.value=false
    runningCode.value=false
    reviewRevision.value++
  }
}
const configuring=ref(false)
const dispatcher=ref<InstanceType<typeof DispatchDocument>|null>(null)
const editor=ref<InstanceType<typeof TaskDetails>|null>(null)
function newTask(goal='',doc?:Document){
  const project=selectedProject.value
  if(!project||editingTask.value||(doc&&doc.projectId!==project.id))return
  if(doc&&!documents.value.some(d=>d.id===doc.id&&d.version===doc.version))documents.value.unshift(doc)
  page.value='board'
  const task=new TaskModel({projectId:project.id,status:'needs_info',title:doc?.title||Array.from(goal).slice(0,60).join(''),description:goal,documentId:doc?.id,documentVersion:doc?.version})
  task.details.priority='标准'
  editingTask.value=task
}
let pendingLayout:ReturnType<typeof Desk.DraftLayout>|undefined
const generating=ref(false)
const layoutMessage=ref('')
const specsForReview=computed(()=>latestDocuments.value.filter(d=>['需求规格','缺陷规格'].includes(d.kind)))
const pendingSpecs=computed(()=>specsForReview.value.filter(d=>d.status==='draft'||layouts(documents.value,d)[0]?.status==='draft'))
function openSpec(doc:Document){
 if(doc.status==='draft'){checkingDocument.value=doc;return}
 const existing=tasks.value.find(t=>t.documentId===doc.id&&t.documentVersion===doc.version&&t.status!=='done')
 if(existing)editingTask.value=existing
 else newTask('',doc)
}
async function generateLayout(doc:Document,ids:string[],note:string){
 if(generating.value)return
 generating.value=true
 layoutMessage.value=''
 try{
  pendingLayout=Desk.DraftLayout(doc.projectId,doc.id,doc.version,ids,note)
  const result=await pendingLayout
  if(selectedProject.value?.id===doc.projectId){
   documents.value=[result,...documents.value.filter(d=>d.id!==result.id||d.version!==result.version)]
  }
  const updated=await Desk.ListTasks(doc.projectId)
  if(selectedProject.value?.id===doc.projectId){
   tasks.value=updated
   const current=updated.find(t=>t.id===editingTask.value?.id)
   if(current)editor.value?.syncTask(current)
  }
  setMessage(doc.title+' · 原型已保存，请核对布局',true)
 }catch(e){layoutMessage.value=String(e);setMessage(layoutMessage.value)}
 finally{pendingLayout=undefined;generating.value=false}
}
const dispatch=ref<{title:string,description:string,project:Project,origin:Task|null}|null>(null)
const dispatchStatus=ref('')
const finishedDraft=ref<Document|null>(null)
function openDispatch(title='',description=''){
  if(dispatch.value){dispatcher.value?.show();return}
  if(!selectedProject.value)return
  dispatchStatus.value=''
  finishedDraft.value=null
  dispatch.value={title,description,project:selectedProject.value,origin:editingTask.value}
}
function dispatchSaved(doc:Document){
  const source=dispatch.value
  if(!source||source.project.id!==doc.projectId)return
  dispatch.value=null
  dispatchStatus.value=''
  finishedDraft.value=doc
  if(selectedProject.value?.id===doc.projectId){
    documents.value=[doc,...documents.value.filter(d=>d.id!==doc.id)]
    if(editingTask.value&&editingTask.value===source.origin)editor.value?.selectDraft(doc)
  }
  setMessage(source.project.name+' · 需求草稿已保存，等待确认',true)
}
async function openScheduleDocs(project:Project,id?:string,version?:number){
  await selectProject(project)
  if(projectError.value||selectedProject.value?.id!==project.id)return
  page.value='specs'
  if(id){
    await nextTick()
    document.getElementById('spec-'+id+'-'+version)?.scrollIntoView({block:'center'})
  }
}
async function viewDraft(){
  const doc=finishedDraft.value
  const project=projects.value.find(p=>p.id===doc?.projectId)
  if(!doc||!project)return setMessage('请检查项目是否已归档')
  await selectProject(project)
  if(projectError.value||selectedProject.value?.id!==doc.projectId)return
  page.value='specs'
  finishedDraft.value=null
}
function receiveDocument(doc:Document){
  documents.value.unshift(doc)
  if(editingTask.value) {
    editor.value?.selectDraft(doc)
  } else {
    page.value='specs'
    setMessage('已保存需求草稿，请核对后确认版本',true)
  }
}
async function taskSaved(message:string,startedId?:string,direct=false){
  editingTask.value=null
  await refresh()
  const started=tasks.value.find(t=>t.id===startedId && t.status==='in_progress')
  if(started){
    openRun(started)
    if(direct&&selectedProject.value?.folders.length===1)void runCode(false)
  }
  setMessage(message,true)
}
const reviewing = ref<Task|null>(null)
const dragging = ref<Task|null>(null)
async function verificationSaved(){
  reviewing.value=null
  await refresh()
  setMessage('验证结果已保存并计入工作记录',true)
}
function logFlow(summary:string){
  startNewLog()
  logSummary.value=summary
}

type Page = 'overview' | 'board' | 'specs' | 'schedule' | 'flow' | 'tickets' | 'logs' | 'reports' | 'settings' | 'agents' | 'verification'

const page = ref<Page>('overview')
const showMoreNav = ref(false)
const projects = ref<Project[]>([])
const archivedProjects = ref<Project[]>([])
const selectedProject = ref<Project | null>(null)
const tasks = ref<Task[]>([])
const documents = ref<Document[]>([])
const workLogs = ref<WorkLog[]>([])
const reports = ref<WeeklyReport[]>([])
const activeReport = ref<WeeklyReport | null>(null)
const busy = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
const dataDirectory = ref('')
const [defaultReportStart, defaultReportEnd] = currentWeek()
const reportStart = ref(defaultReportStart)
const reportEnd = ref(defaultReportEnd)
const reportProjectId = ref('')
const logStart = ref(defaultReportStart)
const logEnd = ref(defaultReportEnd)
const logProjectId = ref('')

const showProjectForm = ref(false)
const showProjectAdvanced = ref(false)
const showDocumentForm = ref(false)
const showLogForm = ref(false)
const editingLog = ref<WorkLog | null>(null)
const editingProject = ref<Project | null>(null)
const reviseDocument = ref<Document | null>(null)
const projectName = ref('')
const projectDescription = ref('')
const projectGoal = ref('')
const projectTechStack = ref('')
const projectConstraints = ref('')
const projectFolders = ref<Folder[]>([])
const documentTitle = ref('')
const documentBody = ref('')
const documentKind = ref('需求规格')
const documentKinds = ['需求规格', '缺陷规格', '技术设计', 'PRD', 'ADR', '测试计划', '测试报告', '发布说明', '复盘']
const logCategory = ref('other')
const logSummary = ref('')
const logDate = ref(localDate(new Date()))
const logProject = ref('')

const defaults = [
  { id: 'needs_info', title: '待补充规格', tone: 'amber' },
  { id: 'ready', title: '待办', tone: 'blue' },
  { id: 'in_progress', title: '进行中', tone: 'violet' },
  { id: 'review', title: '待验收', tone: 'teal' },
  { id: 'done', title: '已完成', tone: 'green' },
  { id: 'blocked', title: '已阻塞', tone: 'red' },
]
const boardList=ref(false)
const columns=ref(defaults.map(c=>({...c,title:localStorage.getItem('column-'+c.id)||c.title})))
function renameColumn(index:number){
  const col=columns.value[index]
  col.title=col.title.trim()||defaults[index].title
  localStorage.setItem('column-'+col.id,col.title)
}
const latestVersionByDocument = computed(() => {
  const latest = new Map<string, number>()
  for (const document of documents.value) {
    latest.set(document.id, Math.max(latest.get(document.id) ?? 0, document.version))
  }
  return latest
})
const latestDocuments = computed(() => documents.value.filter(item => latestVersionByDocument.value.get(item.id) === item.version))
const activeTaskCount = computed(() => tasks.value.filter(item => item.status !== 'done').length)
const logCategoryLabels: Record<string, string> = { meeting: '会议', support: '临时支持', other: '其他工作', progress: '任务进展', delivery: '已验收交付', risk: '风险与阻塞' }
const pageLabels: Record<Page, string> = { overview: '总览', board: '任务看板', specs: '需求文档', schedule: '项目排期', flow: '业务流程图', tickets:'独立工单', logs: '工作记录', reports: '周报', settings: '设置', agents:'AI 协作', verification:'测试与验证' }
const testTaskId=ref('')
const testTask=computed(()=>tasks.value.find(t=>t.id===testTaskId.value && t.projectId===selectedProject.value?.id))
const configuredItem=ref(0)
async function commandSaved(index:number){
  if(page.value==='verification') configuredItem.value=index
  reviewing.value=null
  await refresh()
  configuredItem.value=0
  setMessage('测试命令配置已保存，未执行命令',true)
}

function localDate(date: Date) {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function currentWeek(): [string, string] {
  const monday = new Date()
  monday.setHours(0, 0, 0, 0)
  monday.setDate(monday.getDate() - (monday.getDay() + 6) % 7)
  const sunday = new Date(monday)
  sunday.setDate(monday.getDate() + 6)
  return [localDate(monday), localDate(sunday)]
}

function setMessage(message: string, success = false) {
  errorMessage.value = success ? '' : message
  successMessage.value = success ? message : ''
  window.setTimeout(() => {
    errorMessage.value = ''
    successMessage.value = ''
  }, 4500)
}

async function loadProjects() {
  projects.value = (await Desk.ListProjects()) ?? []
  archivedProjects.value = (await Desk.ListArchivedProjects()) ?? []
  dataDirectory.value = await Desk.DataDirectory()
  if (selectedProject.value) {
    const current = projects.value.find(item => item.id === selectedProject.value?.id)
    if (current) await selectProject(current)
    else clearProject()
  } else {
    const remembered = localStorage.getItem('edict.selectedProject')
    const current = projects.value.find(item => item.id === remembered) ?? projects.value[0]
    if (current) await selectProject(current)
  }
}

let projectRequest=0
const loadingProject=ref(false),projectError=ref('')
function clearProject(){
  projectRequest++
  loadingProject.value=false
  projectError.value=''
  selectedProject.value=null
  testTaskId.value=''
  tasks.value=[]
  documents.value=[]
  editingTask.value=null
  reviewing.value=null
}

async function selectProject(project: Project) {
  if(selectedProject.value?.id!==project.id){
    tasks.value=[]
    documents.value=[]
    testTaskId.value=''
  }
  selectedProject.value = project
  localStorage.setItem('edict.selectedProject', project.id)
  const request=++projectRequest
  loadingProject.value=true
  projectError.value=''
  try{
    const [projectTasks,projectDocuments]=await Promise.all([Desk.ListTasks(project.id),Desk.ListDocuments(project.id)])
    if(request!==projectRequest)return
    tasks.value=projectTasks??[]
    documents.value=projectDocuments??[]
  }catch(e){
    if(request!==projectRequest)return
    projectError.value=String(e)
    setMessage(projectError.value)
  }finally{if(request===projectRequest)loadingProject.value=false}
}

function openQueueTask(task:Task){
  if(task.projectId!==selectedProject.value?.id||loadingProject.value||projectError.value)return
  if(task.status==='in_progress')return openRun(task)
  if(task.status==='review')return reviewing.value=task
  editingTask.value=task
}

function continueWork() {
  const project=selectedProject.value
  if(!project)return startNewProject()
  const active=projectQueue(tasks.value,project.id).all[0]
  if(!active)return newTask()
  openQueueTask(active)
}

async function refresh() {
  busy.value = true
  try {
    await loadProjects()
    await Promise.all([loadWorkLogs(), loadReports()])
  } catch (error) {
    setMessage(String(error))
  } finally {
    busy.value = false
  }
}

async function loadWorkLogs() {
  workLogs.value = (await Desk.ListWorkLogs(logStart.value, logEnd.value, logProjectId.value)) ?? []
}

async function loadReports() {
  reports.value = (await Desk.ListWeeklyReports()) ?? []
}

function startNewLog() {
  editingLog.value = null
  logCategory.value = 'other'
  logSummary.value = ''
  logDate.value = localDate(new Date())
  logProject.value = selectedProject.value?.id ?? ''
  showLogForm.value = true
}

function startLogEdit(entry: WorkLog) {
  editingLog.value = entry
  logCategory.value = entry.category
  logSummary.value = entry.summary
  logDate.value = entry.happenedOn
  logProject.value = entry.projectId ?? ''
  showLogForm.value = true
}

async function saveWorkLog() {
  try {
    if (editingLog.value) {
      await Desk.UpdateWorkLog(editingLog.value.id, logProject.value, logCategory.value, logSummary.value, logDate.value)
    } else {
      await Desk.CreateWorkLog(logProject.value, logCategory.value, logSummary.value, logDate.value)
    }
    showLogForm.value = false
    await Promise.all([loadWorkLogs(), loadReports()])
    setMessage(editingLog.value ? '工作记录已更新' : '工作记录已保存', true)
    editingLog.value = null
  } catch (error) {
    setMessage(String(error))
  }
}

async function generateReport() {
  try {
    activeReport.value = await Desk.GenerateWeeklyReport(reportStart.value, reportEnd.value, reportProjectId.value)
    await loadReports()
    activeReport.value = reports.value.find(report => report.id === activeReport.value?.id) ?? activeReport.value
    setMessage('周报草稿已生成，可继续编辑', true)
  } catch (error) {
    setMessage(String(error))
  }
}

function openReport(report: WeeklyReport) {
  activeReport.value = { ...report, sections: { ...report.sections } }
}

async function saveReport() {
  if (!activeReport.value) return
  try {
    activeReport.value = await Desk.UpdateWeeklyReport(activeReport.value.id, activeReport.value.sections)
    await loadReports()
    setMessage('周报草稿已保存', true)
  } catch (error) {
    setMessage(String(error))
  }
}

const exportPreview=ref<{markdown:string,name:string}>()
async function exportReport() {
  if (!activeReport.value) return
  try {
    const report=await Desk.UpdateWeeklyReport(activeReport.value.id, activeReport.value.sections)
    const markdown = await Desk.ExportWeeklyReportMarkdown(report.id)
    if(activeReport.value?.id===report.id) exportPreview.value={markdown,name:`周报-${report.startDate}-${report.endDate}.md`}
  } catch (error) {
    setMessage(String(error))
  }
}
async function downloadReport(){
  if(!exportPreview.value)return
  try {
    const path = await Desk.SaveMarkdown(exportPreview.value.name, exportPreview.value.markdown)
    exportPreview.value=undefined
    setMessage('已保存到 ' + path, true)
  } catch (error) {
    setMessage(String(error))
  }
}

async function exportDocument(spec: Document) {
  const markdown = `# ${spec.title}\n\n- 类型：${spec.kind}\n- 版本：v${spec.version}\n- 状态：${spec.status === 'confirmed' ? '已确认' : '草稿'}\n\n${spec.body.trim()}\n`
  try {
    const path = await Desk.SaveMarkdown(`${spec.title}-v${spec.version}.md`, markdown)
    setMessage('已保存到 ' + path, true)
  } catch (error) { setMessage(String(error)) }
}

async function openReportSources(report: WeeklyReport) {
  activeReport.value = null
  logStart.value = report.startDate
  logEnd.value = report.endDate
  logProjectId.value = report.projectId ?? ''
  page.value = 'logs'
  try { await loadWorkLogs() } catch (error) { setMessage(String(error)) }
}

const choosingFolder=ref(false)
const folderHints=ref(new WeakMap<Folder,{role:string,hint:string}>())
function addFolder(path = '') {
  projectFolders.value.push({ id: '', name: '', role: '', path, revision: 0 })
  return projectFolders.value[projectFolders.value.length-1]
}

function clearSuggestion(folder:Folder){
  if(folderHints.value.get(folder)?.role===folder.role)folder.role=''
  folderHints.value.delete(folder)
}

async function chooseFolder(folder?: Folder) {
  if(choosingFolder.value)return
  const rows=projectFolders.value
  choosingFolder.value=true
  try {
    const [path,role,hint] = await Desk.ChooseProjectFolder()
    if (!path || !showProjectForm.value || rows!==projectFolders.value || (folder&&!rows.includes(folder))) return
    const normalized=(value:string)=>value.replaceAll('\\','/').replace(/\/+$/,'').toLowerCase()
    if(rows.some(item=>item!==folder&&normalized(item.path)===normalized(path)))return setMessage('该文件夹已添加，请在原行修改用途')
    const row=folder??addFolder(path)
    const previous=folderHints.value.get(row)
    if(!row.role || row.role===previous?.role || (row.path!==path&&['前端','后端','全栈'].includes(row.role)))row.role=role
    row.path=path
    folderHints.value.set(row,{role,hint})
  } catch (error) {
    setMessage(String(error))
  } finally {
    choosingFolder.value=false
  }
}

async function createProject() {
  if (choosingFolder.value)return
  if (!projectName.value.trim()) return setMessage('请先填写项目名称')
  const isEditing = Boolean(editingProject.value)
  const initialName = projectName.value.trim()
  busy.value = true
  try {
    const project = await Desk.SaveProject({
      id: editingProject.value?.id ?? '', createdAt: editingProject.value?.createdAt ?? '',
      name: projectName.value, description: projectDescription.value, goal: projectGoal.value,
      techStack: projectTechStack.value, constraints: projectConstraints.value, folders: projectFolders.value,
    })
    await loadProjects()
    await selectProject(project)
    page.value = 'board'
    projectName.value = ''
    projectDescription.value = ''
    projectGoal.value = ''
    projectTechStack.value = ''
    projectConstraints.value = ''
    projectFolders.value = []
    editingProject.value = null
    showProjectForm.value = false
    setMessage(isEditing ? '项目资料已更新' : '项目已创建', true)
  } catch (error) {
    setMessage(String(error))
  } finally {
    busy.value = false
  }
}

function editProject(project: Project) {
  editingProject.value = project
  projectName.value = project.name
  projectDescription.value = project.description
  projectGoal.value = project.goal
  projectTechStack.value = project.techStack
  projectConstraints.value = project.constraints
  projectFolders.value = project.folders.map(folder => ({ ...folder }))
  showProjectAdvanced.value = true
  showProjectForm.value = true
}

function startNewProject() {
  editingProject.value = null
  projectName.value = ''
  projectDescription.value = ''
  projectGoal.value = ''
  projectTechStack.value = ''
  projectConstraints.value = ''
  projectFolders.value = []
  showProjectAdvanced.value = false
  showProjectForm.value = true
}

function closeProjectForm() {
  showProjectForm.value = false
  editingProject.value = null
  showProjectAdvanced.value = false
}

async function archiveProject(project: Project) {
  if (!window.confirm('归档项目会隐藏它，但保留任务与文档。继续吗？')) return
  try {
    await Desk.ArchiveProject(project.id)
    if (selectedProject.value?.id === project.id) clearProject()
    await loadProjects()
    setMessage('项目已归档', true)
  } catch (error) {
    setMessage(String(error))
  }
}

async function restoreProject(project: Project) {
  try {
    await Desk.RestoreProject(project.id)
    await loadProjects()
    setMessage('项目已恢复', true)
  } catch (error) {
    setMessage(String(error))
  }
}

async function createDocument() {
  if (!selectedProject.value) return setMessage('请先选择项目')
  try {
    const document = await Desk.CreateDocument(selectedProject.value.id, documentTitle.value, documentKind.value, documentBody.value)
    await selectProject(selectedProject.value)
    documentTitle.value = ''
    documentBody.value = ''
    showDocumentForm.value = false
    setMessage('规格草稿已保存，请检查内容后确认版本', true)
    return document
  } catch (error) {
    setMessage(String(error))
  }
}
async function uploadRequirement(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  if (!files.length || !selectedProject.value) return
  const unsupported = files.find(file => !/\.(md|markdown|txt|docx|pdf)$/i.test(file.name) && !file.type.startsWith('text/'))
  if (unsupported) {
    setMessage('需求文档上传支持 Markdown、纯文本、Word（.docx）和 PDF 文件')
    return
  }
  try {
    if (files.some(file => file.size > 2 * 1024 * 1024)) throw new Error('单个文件超过 2 MiB，请压缩或拆分后再上传')
    const toBase64 = (source: File) => new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result).split(',')[1] || '')
      reader.onerror = () => reject(reader.error || new Error('读取文件失败'))
      reader.readAsDataURL(source)
    })
    const sections: string[] = []
    for (const file of files) {
      const saved = await Desk.SaveAttachment(selectedProject.value.id, file.name, file.type, await toBase64(file), '')
      const body = /\.(docx|pdf)$/i.test(file.name) ? (saved.extractedText || '') : await file.text()
      if (!body.trim()) throw new Error(`“${file.name}”没有可提取的正文`)
      sections.push(`## 来源文件：${file.name}\n\n${body.trim()}`)
    }
    const latestDraft = documents.value
      .filter(d => d.projectId === selectedProject.value!.id && d.kind === '需求规格' && d.status === 'draft' && latestVersionByDocument.value.get(d.id) === d.version)
      .sort((a, b) => b.version - a.version)[0]
    const title = files.length === 1
      ? files[0].name.replace(/\.(md|markdown|txt|docx|pdf)$/i, '').trim() || '导入的需求文档'
      : `导入的需求资料（${files.length} 个文件）`
    const body = sections.join('\n\n')
    const document = latestDraft
      ? await Desk.ReviseDocument(latestDraft.id, `${latestDraft.body.trim()}\n\n${body}`)
      : await Desk.CreateDocument(selectedProject.value.id, title, '需求规格', body)
    await selectProject(selectedProject.value)
    setMessage(`已将 ${files.length} 个文件合并到同一份需求资料中，请审议并确认 v${document.version}`, true)
  } catch (error) {
    setMessage(String(error))
  }
}

async function saveRevision() {
  if (!reviseDocument.value) return
  try {
    await Desk.ReviseDocument(reviseDocument.value.id, documentBody.value)
    const project = selectedProject.value
    if (project) await selectProject(project)
    reviseDocument.value = null
    documentBody.value = ''
    showDocumentForm.value=false
    setMessage('新草稿版本已保存，旧版本保持不变', true)
  } catch (error) {
    setMessage(String(error))
  }
}

async function confirmDocument(document: Document,proceed=false) {
  if(checkingDocument.value!==document){checkingDocument.value=document;return}
  try {
    const confirmed=await Desk.ConfirmDocument(document.id, document.version)
    checkingDocument.value=null
    if (selectedProject.value) await selectProject(selectedProject.value)
    if(proceed&&selectedProject.value?.id===confirmed.projectId)openSpec(confirmed)
    setMessage(proceed?'需求已确认，请核对开发范围':'文档已确认，未启动开发', true)
  } catch (error) {
    setMessage(String(error))
  }
}

async function moveTask(task: Task, status: string) {
  if (status === 'done' && !window.confirm('确认已检查任务结果并通过验收？')) return
  try {
    await Desk.UpdateTaskStatus(task.id, status)
    if (selectedProject.value) await selectProject(selectedProject.value)
    await loadWorkLogs()
    setMessage('任务状态已更新', true)
  } catch (error) {
    setMessage(String(error))
  }
}

function templateForDocument(kind: string) {
  const templates: Record<string, string[]> = {
    '需求规格': ['# 目标与背景', '', '# 范围与约束', '', '# 预期行为', '', '# 验收标准', ''],
    '缺陷规格': ['# 现象', '', '# 复现条件', '', '# 预期行为', '', '# 回归验证方式', ''],
    '技术设计': ['# 背景与目标', '', '# 设计范围', '', '# 架构与数据流', '', '# 接口与数据结构', '', '# 迁移与兼容', '', '# 风险与验证', ''],
    'PRD': ['# 产品背景', '', '# 目标用户与问题', '', '# 产品目标', '', '# 功能范围', '', '# 用户故事与优先级', '', '# 用户流程', '', '# 验收标准', '', '# 待决策', ''],
    'ADR': ['# 状态', '', '# 背景与问题', '', '# 决策', '', '# 备选方案', '', '# 后果', ''],
    '测试计划': ['# 测试目标', '', '# 测试范围', '', '# 测试环境', '', '# 测试场景', '', '# 通过标准', ''],
    '测试报告': ['# 测试版本与环境', '', '# 执行摘要', '', '# 测试结果', '', '# 未通过项', '', '# 结论', ''],
    '发布说明': ['# 版本信息', '', '# 新增功能', '', '# 修复内容', '', '# 已知问题', '', '# 升级说明', ''],
    '复盘': ['# 事项概述', '', '# 结果', '', '# 做得好的部分', '', '# 遇到的问题', '', '# 改进措施', ''],
  }
  return (templates[kind] ?? templates['需求规格']).join('\n')
}

function startNewDocument() {
  reviseDocument.value = null
  documentTitle.value = ''
  documentKind.value = '需求规格'
  documentBody.value = templateForDocument(documentKind.value)
  showDocumentForm.value = true
}

function selectDocumentKind(kind: string) {
  documentKind.value = kind
  documentBody.value = templateForDocument(kind)
}

function startRevision(document: Document) {
  reviseDocument.value = document
  documentTitle.value = document.title
  documentBody.value = document.body
  showDocumentForm.value = true
}

function formatDate(value: string) {
  const date = /^\d{4}-\d{2}-\d{2}$/.test(value) ? new Date(`${value}T00:00:00`) : new Date(value)
  return new Intl.DateTimeFormat('zh-CN', { month: 'short', day: 'numeric' }).format(date)
}

onMounted(refresh)
onMounted(async()=>{codex.value=await Desk.CodexPath()})
</script>

<template>
  <div class="app-shell">
    <aside class="sidebar">
      <div class="brand-row">
        <img class="brand-mark" src="./edict.png" alt="" />
        <div><div class="brand-name">Edict</div><div class="brand-subtitle">LOCAL STUDIO</div></div>
        <span class="local-dot" title="数据保存在本机"></span>
      </div>

      <div class="nav-label">工作空间</div>
      <button class="nav-item" :class="{ active: page === 'overview' }" @click="page = 'overview'">
        <StudioIcon name="home"/><span>总览</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'board' }" @click="page = 'board'">
        <StudioIcon name="board"/><span>任务看板</span><span v-if="activeTaskCount" class="nav-count">{{ activeTaskCount }}</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'specs' }" @click="page = 'specs'">
        <StudioIcon name="file"/><span>需求文档</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'schedule' }" @click="page = 'schedule'">
        <StudioIcon name="report"/><span>项目排期</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'tickets' }" @click="ticketSource=null;page='tickets'">
        <StudioIcon name="ticket"/><span>独立工单</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'logs' }" @click="page = 'logs'">
        <StudioIcon name="log"/><span>工作记录</span>
      </button>
      <button class="nav-more-toggle" @click="showMoreNav=!showMoreNav">{{showMoreNav?'收起更多功能':'更多功能'}} <span>{{showMoreNav?'⌃':'⌄'}}</span></button>
      <div v-if="showMoreNav" class="nav-more">
        <button class="nav-item" :class="{ active: page === 'flow' }" @click="page = 'flow'"><StudioIcon name="flow"/><span>业务流程图</span></button>
        <button class="nav-item" :class="{ active: page === 'verification' }" @click="page='verification'"><StudioIcon name="test"/><span>测试与验证</span></button>
        <button class="nav-item" :class="{ active: page === 'agents' }" @click="page='agents'"><StudioIcon name="spark"/><span>AI 协作</span></button>
        <button class="nav-item" :class="{ active: page === 'reports' }" @click="page = 'reports'"><StudioIcon name="report"/><span>周报</span></button>
      </div>
      <div class="nav-label projects-label">项目</div>
      <div class="project-list">
        <button v-for="project in projects" :key="project.id" class="project-nav" :class="{ selected: selectedProject?.id === project.id }" @click="selectProject(project); page = 'board'">
          <span class="project-color">{{ project.name.slice(0, 1).toUpperCase() }}</span><span class="project-nav-name">{{ project.name }}</span>
        </button>
        <button class="add-project-nav" @click="startNewProject"><span>＋</span> 新建项目</button>
      </div>

      <div class="sidebar-bottom">
        <button class="nav-item" :class="{ active: page === 'settings' }" @click="page = 'settings'">
          <StudioIcon name="settings"/><span>设置</span>
        </button>
        <div class="profile-row"><div class="profile-avatar">你</div><div><div class="profile-name">本地用户</div><div class="profile-status">个人工作空间</div></div></div>
      </div>
    </aside>

    <main class="main-area">
      <header class="topbar">
        <div class="breadcrumbs"><span>Edict Local Studio</span><span class="crumb-sep">/</span><strong>{{ pageLabels[page] }}</strong></div>
        <div class="topbar-actions">
          <button v-if="generating" class="text-button" @click="pendingLayout?.cancel()">原型生成中 · 停止</button>
          <button v-if="dispatchStatus" class="text-button" role="status" @click="dispatcher?.show()">{{dispatchStatus}} · 查看</button>
          <button v-else-if="finishedDraft" class="text-button" @click="viewDraft">需求草稿已保存 · 查看</button>
          <span v-else class="sync-status"><i></i> 本地数据已保存</span>
          <button class="icon-button" aria-label="刷新" @click="refresh"><StudioIcon name="refresh"/></button>
        </div>
      </header>

      <section class="content-area">
        <div v-if="errorMessage" class="notice error-notice">{{ errorMessage }}</div>
        <div v-if="successMessage" class="notice success-notice">{{ successMessage }}</div>

        <QuickRun v-if="['overview','board','agents'].includes(page)" :project-id="selectedProject?.id" :project-name="selectedProject?.name" :has-spec="hasSpec" @saved="receiveDocument" @develop="newTask" />
        <template v-if="page === 'overview'">
          <div class="page-heading">
            <div><div class="eyebrow">当前项目</div><h1>{{selectedProject?.name||'工作总览'}}</h1>
              <p v-if="selectedProject">{{ selectedProject.goal || "查看项目进展，处理接下来的任务。" }}</p>
            </div>
            <div class="topbar-actions">
              <select v-if="projects.length>1" aria-label="切换总览项目" :value="selectedProject?.id" @change="selectProject(projects[($event.target as HTMLSelectElement).selectedIndex])">
                <option v-for="project in projects" :key="project.id" :value="project.id">{{project.name}}</option>
              </select>
              <button v-if="selectedProject" class="button secondary" :disabled="loadingProject||!!projectError" @click="continueWork">{{activeTaskCount?'处理首项':'新建任务'}}</button>
              <button class="button primary" @click="startNewProject">＋ 新建项目</button>
            </div>
          </div>
          <p v-if="busy||loadingProject" role="status">正在加载项目待办…</p>
          <p v-else-if="projectError" role="alert">项目读取失败 · {{projectError}} <button class="text-button" @click="refresh">重新加载</button></p>
          <template v-else-if="selectedProject">
            <TaskQueue :key="selectedProject.id" :tasks="tasks" :project-id="selectedProject.id" :failed-ids="failedIds"
              @open="openQueueTask" @history="reviewing=$event" @board="page='board'" @create="newTask()" />
            <div v-if="pendingSpecs.length" class="pending-specs"><b>待确认 · {{pendingSpecs.length}}</b>
              <button v-for="doc in pendingSpecs" class="text-button" @click="openSpec(doc)">{{doc.title}} · {{doc.status==='draft'?'确认需求':'确认布局'}} →</button>
            </div>
            <button v-if="latestDocuments.some(doc=>doc.kind!=='页面原型'&&doc.status==='draft')" class="text-button" @click="page='specs'">
              查看当前项目的 {{latestDocuments.filter(doc=>doc.kind!=='页面原型'&&doc.status==='draft').length}} 份最新草稿 →
            </button>
          </template>
          <div class="section-heading"><div><h2>最近项目</h2></div><button class="text-button" @click="startNewProject">＋ 添加项目</button></div>
          <div v-if="projects.length" class="project-grid">
            <article v-for="project in projects" :key="project.id" class="project-card" @click="selectProject(project); page = 'board'">
              <div class="project-card-top"><span class="project-color large-color">{{ project.name.slice(0, 1).toUpperCase() }}</span><button class="more-button" aria-label="归档项目" @click.stop="archiveProject(project)">···</button></div>
              <h3>{{ project.name }}</h3><p>{{ project.goal || project.description || '还没有项目目标。添加目标和约束，帮助任务保持清晰。' }}</p>
              <div class="project-card-footer"><span class="mini-count">{{project.id===selectedProject?.id&&!loadingProject&&!projectError?activeTaskCount+' 项未完成':project.folders.length+' 个关联目录'}}</span><span>打开项目 <b>→</b></span></div>
            </article>
            <button class="project-card new-project-card" @click="startNewProject"><span class="new-project-plus">＋</span><strong>创建新项目</strong><small>从已确认的需求开始</small></button>
          </div>
          <div v-else class="empty-state"><div class="empty-art">▤</div><h3>先创建一个项目</h3><p>将项目目标和代码目录整理到同一个本地工作区。</p><button class="button primary" @click="startNewProject">创建第一个项目</button></div>
        </template>

        <template v-else-if="page === 'board'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">{{ selectedProject?.name || '选择一个项目' }}</div><h1>任务看板</h1></div>
            <div class="topbar-actions">
              <button class="text-button" :disabled="!selectedProject" @click="openDispatch()">编写需求文档</button>
              <button class="button primary" :disabled="!selectedProject" @click="newTask()">新建任务</button>
            </div>
          </div>
          <div v-if="!selectedProject" class="empty-state"><div class="empty-art">▦</div><h3>选择一个项目开始</h3><p>从侧边栏选择项目，或先创建一个新项目。</p><button class="button primary" @click="startNewProject">新建项目</button></div>
          <div v-else class="board-wrap"><div class="board-toolbar"><span><i class="tiny-check"></i> {{ tasks.length }} 项任务</span><div class="view-switch" aria-label="任务视图">
              <button :aria-pressed="!boardList" @click="boardList=false"><StudioIcon name="board"/>看板</button>
              <button :aria-pressed="boardList" @click="boardList=true"><StudioIcon name="list"/>列表</button>
            </div></div><div class="board-grid" :class="{'as-list':boardList}">
            <section v-for="column in columns" :key="column.id" class="board-column" @dragover.prevent @drop.prevent="dragging && dragging.status!==column.id && moveTask(dragging,column.id)">
              <div class="column-heading"><span class="column-dot" :class="column.tone"></span><h2>{{ column.title }}</h2><span class="column-count">{{ tasks.filter(task => task.status === column.id).length }}</span></div>
              <div class="task-stack">
                <article v-for="task in tasks.filter(item => item.status === column.id)" :key="task.id" class="task-card" draggable="true" @dragstart="dragging=task" @dragend="dragging=null">
                  <button class="task-link" @click="editingTask=task">{{task.title}}</button>
                  <p v-if="task.details.owner || task.details.due">{{task.details.owner}} {{task.details.due}}</p>
                  <div class="task-card-bottom">
                    <button v-if="task.status==='in_progress'" class="text-button" @click="openRun(task)">编码并测试</button>
                    <button v-else-if="['review','done'].includes(task.status)" class="text-button" @click="reviewing=task">{{task.status==='done'?'查看验收':'验证与验收'}}</button>
                    <button v-else class="text-button" @click="editingTask=task">{{nextStep(!!task.documentId,task.details) || (task.status==='blocked'?'查看阻塞':'开始开发')}}</button>
                    <details class="task-binding-history"><summary>更多</summary>
                      <button class="text-button" @click="editingTask=task">任务详情</button>
                      <button class="text-button" @click="reviewing=task">验证与时间线</button>
                      <select v-if="task.status!=='done'" :value="task.status" aria-label="更改任务状态" @change="moveTask(task, ($event.target as HTMLSelectElement).value); ($event.target as HTMLSelectElement).value=task.status"><option v-for="next in columns" :key="next.id" :value="next.id">{{next.id===task.status?'移动任务':'移至 '+next.title}}</option></select>
                    </details>
                  </div>
                </article>
                <div v-if="tasks.filter(task => task.status === column.id).length === 0 && column.id !== 'needs_info'" class="column-empty">暂无任务</div>
              </div>
            </section>
          </div></div>
        </template>

        <template v-else-if="page === 'specs'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">{{selectedProject?.name || "项目资料"}}</div><h1>需求文档</h1><p>没有上传或编写需求文档时，项目不会被视为有需求。每次修订都会保留历史版本。</p></div><div class="topbar-actions"><label class="button secondary" :class="{disabled:!selectedProject}">上传需求文档（可多选，合并为一份）<input type="file" multiple accept=".md,.markdown,.txt,.docx,.pdf,text/markdown,text/plain,application/vnd.openxmlformats-officedocument.wordprocessingml.document,application/pdf" hidden :disabled="!selectedProject" @change="uploadRequirement"></label><button class="text-button" :disabled="!selectedProject" @click="startNewDocument">手写文档</button><button class="button primary" :disabled="!selectedProject" @click="openDispatch()"><span>＋</span> 编写需求文档</button></div></div>
          <div v-if="!selectedProject" class="empty-state"><div class="empty-art">▤</div><h3>先选择一个项目</h3><p>规格文档与项目绑定，便于后续任务准确引用。</p></div>
          <div v-else-if="documents.length" class="document-list">
            <article v-for="document in documents.filter(d=>d.kind!=='页面原型')" :key="`${document.id}-${document.version}`" :id="'spec-'+document.id+'-'+document.version" class="document-card">
              <div class="document-icon">▤</div><div class="document-main"><div class="document-title-row"><h3>{{ document.title }}</h3><span class="version-pill">v{{ document.version }}</span><span class="status-pill" :class="document.status">{{ document.status === 'confirmed' ? '已确认' : '草稿' }}</span></div><div class="document-meta">{{ document.kind }} <span>·</span> 更新于 {{ formatDate(document.confirmedAt || document.createdAt) }}</div><p class="document-preview">{{ document.body.slice(0, 200) }}</p></div>
              <div class="document-actions"><button v-if="document.status==='confirmed'&&specsForReview.includes(document)" class="button primary small" @click="openSpec(document)">{{layouts(documents,document)[0]?.status==='draft'?'确认布局':'进入开发'}}</button><button class="button secondary small" @click="exportDocument(document)">导出 Markdown</button><button v-if="document.status === 'confirmed'" class="button secondary small" @click="startRevision(document)">从此版新建修订</button><button v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) === document.version" class="button secondary small" @click="startRevision(document)">继续编辑</button><button v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) === document.version" class="button primary small" @click="confirmDocument(document)">确认版本</button><button v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) !== document.version" class="button secondary small" @click="startRevision(document)">恢复为新修订</button><span v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) !== document.version" class="document-meta">旧版本保留不变</span></div>
            </article>
          </div>
          <div v-else class="empty-state"><div class="empty-art">✎</div><h3>还没有需求文档</h3><p>可以一次上传多个 Markdown、纯文本、Word 或 PDF 文件，工作台会合并为一份需求资料。也可以直接编写。确认后任务才能开工。</p><div class="topbar-actions"><label class="button secondary">上传需求文档（可多选，合并为一份）<input type="file" multiple accept=".md,.markdown,.txt,.docx,.pdf,text/markdown,text/plain,application/vnd.openxmlformats-officedocument.wordprocessingml.document,application/pdf" hidden @change="uploadRequirement"></label><button class="button primary" @click="openDispatch()">编写需求文档</button></div></div>
        </template>

        <ProjectSchedule v-else-if="page==='schedule'" :projects="projects" :initial-project-id="selectedProject?.id" @open-docs="openScheduleDocs" />

        <template v-else-if="page==='verification'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">{{ selectedProject?.name }}</div><h1>测试与验证</h1><p>按任务绑定的规格检查产物，失败项会同步计入周报风险。</p></div></div>
          <div class="board-toolbar" v-if="tasks.length"><label>研发任务
            <select v-model="testTaskId"><option value="">选择任务</option><option v-for="t in tasks" :key="t.id" :value="t.id">{{t.title}} · {{defaults.find(d=>d.id===t.status)?.title}}</option></select>
          </label></div>
          <TaskReview v-if="testTask" :key="testTask.id+testTask.updatedAt+reviewRevision" :initial-item="configuredItem" :task="testTask" :documents="documents" @run="openRun" @saved="verificationSaved" @configured="commandSaved" />
          <div v-else class="empty-state"><h3>{{tasks.length?'选择任务查看验收项和历史结果':'请先选择项目并创建研发任务'}}</h3><button class="button" @click="page='board'">任务看板</button></div>
        </template>
        <template v-else-if="page === 'flow'">
          <BusinessFlow v-if="selectedProject" :key="selectedProject.id" :project="selectedProject" :documents="documents" @log="logFlow" />
          <div v-else class="empty-state"><h3>请先从侧边栏选择项目</h3></div>
        </template>
        <Agents v-else-if="page==='agents'" :key="selectedProject?.id" :project-id="selectedProject?.id" :tasks="tasks" :documents="documents" :codex="codex" @detected="codex=$event" @changed="refresh" />
        <Tickets v-else-if="page==='tickets'" :source="ticketSource" @changed="loadWorkLogs" />
        <template v-else-if="page === 'logs'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">会议、支持与研发进展</div><h1>工作记录</h1><p>记录可关联项目，也可以留空用于跨项目周报中的杂项。</p></div><button class="button primary" @click="startNewLog"><span>＋</span> 补记工作</button></div>
          <div class="board-toolbar log-filters"><label>开始日期<input v-model="logStart" type="date" @change="loadWorkLogs" /></label><label>结束日期<input v-model="logEnd" type="date" @change="loadWorkLogs" /></label><label>项目<select v-model="logProjectId" @change="loadWorkLogs"><option value="">全部项目与杂项</option><option v-for="project in projects" :key="project.id" :value="project.id">{{ project.name }}</option></select></label><span>{{ workLogs.length }} 条记录</span></div>
          <div v-if="workLogs.length" class="worklog-list">
            <article v-for="entry in workLogs" :key="entry.id" class="worklog-card"><div class="worklog-date">{{ formatDate(entry.happenedOn) }}</div><div class="worklog-content"><div class="document-title-row"><span class="status-pill" :class="entry.source === 'manual' ? 'draft' : 'confirmed'">{{ logCategoryLabels[entry.category] || entry.category }}</span><span class="document-meta">{{ entry.projectName || '无项目杂项' }}<span> · </span>{{ entry.source === 'manual' ? '手动记录' : entry.source === 'ticket' ? '工单动态' : '任务里程碑' }}</span></div><p>{{ entry.summary }}</p></div><button v-if="entry.source === 'manual'" class="button secondary small" @click="startLogEdit(entry)">编辑</button><button v-if="entry.source==='manual'" class="button secondary small" @click="ticketSource=entry;page='tickets'">建工单</button></article>
          </div>
          <div v-else class="empty-state"><div class="empty-art">✎</div><h3>这段时间还没有记录</h3><p>可以补记会议、临时支持或其他工作，项目归属可选。</p><button class="button primary" @click="startNewLog">补记一条</button></div>
        </template>

        <template v-else-if="page === 'reports'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">按记录汇总，可编辑并导出</div><h1>周报</h1><p>默认按本地时区的周一至周日汇总，所有进展都能回查来源。</p></div></div>
          <div class="report-layout">
            <section class="report-sidebar"><div class="settings-card report-generator"><div><h2>生成周报草稿</h2><p>模板生成不调用 AI。</p></div><label>开始日期<input v-model="reportStart" type="date" /></label><label>结束日期<input v-model="reportEnd" type="date" /></label><label>项目<select v-model="reportProjectId"><option value="">跨项目</option><option v-for="project in projects" :key="project.id" :value="project.id">{{ project.name }}</option></select></label><button class="button primary" @click="generateReport">生成草稿</button></div>
              <div class="saved-reports"><h2>已保存的周报</h2><button v-for="report in reports" :key="report.id" class="saved-report-item" :class="{ selected: activeReport?.id === report.id }" @click="openReport(report)"><strong>{{ report.projectName || '跨项目' }}</strong><span>{{ report.startDate }} — {{ report.endDate }}</span><small>{{ report.sources.length }} 条来源记录</small></button><p v-if="!reports.length" class="column-empty">还没有保存的周报</p></div>
            </section>
            <section v-if="activeReport" class="report-editor"><div class="report-editor-heading"><div><div class="eyebrow">{{ activeReport.projectName || '跨项目' }} · {{ activeReport.startDate }} 至 {{ activeReport.endDate }}</div><h2>周报草稿</h2></div><div class="document-actions"><button class="button secondary small" @click="openReportSources(activeReport)">查看来源</button><button class="button secondary small" @click="exportReport">导出 Markdown</button><button class="button primary small" @click="saveReport">保存修改</button></div></div><label>本周完成<textarea v-model="activeReport.sections.completed" rows="4" placeholder="待补充"></textarea></label><label>进行中<textarea v-model="activeReport.sections.ongoing" rows="4" placeholder="待补充"></textarea></label><label>风险与阻塞<textarea v-model="activeReport.sections.risks" rows="3" placeholder="待补充"></textarea></label><label>会议与杂项<textarea v-model="activeReport.sections.miscellaneous" rows="3" placeholder="待补充"></textarea></label><label>下周计划<textarea v-model="activeReport.sections.nextWeek" rows="3" placeholder="填写下周计划"></textarea></label><div class="report-sources"><h3>来源记录</h3><p v-if="!activeReport.sources.length">本周没有来源记录，可在工作记录中补充。</p><div v-for="(source, index) in activeReport.sources" :key="source.id" class="report-source-item"><span>{{ index + 1 }}.</span><span>{{ source.happenedOn }} · {{ source.projectName || '无项目' }} · {{ source.summary }}</span></div></div></section>
            <div v-else class="empty-state report-empty"><div class="empty-art">▧</div><h3>生成或选择一份周报</h3><p>草稿会保留记录来源，你可以编辑后导出 Markdown。</p></div>
          </div>
        </template>

        <template v-else>
          <div class="page-heading compact-heading"><div><div class="eyebrow">本地工作区</div><h1>设置</h1><p>查看应用数据位置和当前项目工作区。</p></div></div>
          <DataSettings :project-id="selectedProject?.id" @changed="refresh" />
          <details class="report-editor"><summary>看板列名称</summary><label v-for="(c,i) in columns" :key="c.id">{{defaults[i].title}} <input v-model="c.title" maxlength="14" @change="renameColumn(i)"></label></details>
          <section class="settings-card"><div><h2>当前数据库目录</h2><p>缓存、备份和导出位于安装目录下的 data 文件夹。</p></div><code>{{ dataDirectory }}</code></section>
          <section v-if="selectedProject" class="settings-card project-details-card"><div><h2>{{ selectedProject.name }}</h2><p>{{ selectedProject.description || '项目说明未填写' }}</p><p><strong>目标</strong> {{ selectedProject.goal || '未填写' }}</p><p><strong>技术栈</strong> {{ selectedProject.techStack || '未填写' }}</p><p><strong>约束</strong> {{ selectedProject.constraints || '未填写' }}</p><p><strong>工作区目录 · {{ selectedProject.folders.length }}</strong></p>
            <p v-for="folder in selectedProject.folders" :key="folder.id" class="folder-path">
              <strong>{{ folder.role || '未分类' }} · {{ folder.name }}</strong> {{ folder.path }}
            </p></div><button class="button secondary small" @click="editProject(selectedProject)">编辑项目</button></section>
          <section class="settings-card archived-projects"><div><h2>已归档项目</h2><p>归档不会删除项目任务或文档，可随时恢复。</p></div><span v-if="!archivedProjects.length" class="document-meta">暂无归档项目</span><div v-else class="archived-project-list"><div v-for="project in archivedProjects" :key="project.id"><strong>{{ project.name }}</strong><span>{{ project.description || project.folders[0]?.path || '保留的项目资料' }}</span><button class="button secondary small" @click="restoreProject(project)">恢复</button></div></div></section>
          <div class="permission-note"><span>ⓘ</span><div><strong>权限按需申请</strong><p>当前版本不会自动读取项目目录。后续代码访问和命令执行功能会在操作前显示范围并等待你确认。</p></div></div>
        </template>
      </section>
    </main>
  </div>

  <div v-if="checkingDocument" class="modal-backdrop">
    <div class="modal-card document-modal">
      <h2>{{checkingDocument.title}} · v{{checkingDocument.version}}</h2>
      <p>请逐项核对范围和验收条件。仅需求规格或缺陷规格可以作为研发开工依据。</p>
      <pre style="white-space:pre-wrap;overflow-wrap:anywhere;max-height:50vh;overflow:auto">{{checkingDocument.body}}</pre>
      <div class="modal-actions"><button class="button secondary" @click="checkingDocument=null">返回</button>
        <button class="button primary" @click="confirmDocument(checkingDocument)">确认并仅保存</button>
        <button v-if="['需求规格','缺陷规格'].includes(checkingDocument.kind)" class="button primary" @click="confirmDocument(checkingDocument,true)">确认需求并继续</button>
      </div>
      <p v-if="errorMessage" role="alert">{{errorMessage}}</p>
    </div>
  </div>
  <div v-if="executing && selectedProject" class="modal-backdrop">
    <form class="modal-card document-modal" @submit.prevent="runCode(false)">
      <div class="modal-header"><h2>{{executing.title}}</h2><button type="button" class="close-button" :disabled="runningCode||scanningTech" @click="executing=null">×</button></div>
      <label v-for="f in selectedProject.folders" :key="f.id" class="workspace-access">
        <span>{{f.name}} {{f.role}}<small>{{f.path}}</small></span>
        <select v-model="runModes[f.id+':'+f.revision]" :disabled="runningCode||scanningTech">
          <option value="">不访问</option><option value="read">只读参考</option><option value="write">允许编码</option>
        </select>
      </label>
      <p v-if="!selectedProject.folders.length">请先编辑项目，添加本地代码目录。</p>
      <label>补充指令（可选）<input v-model.trim="runGoal" :disabled="runningCode" placeholder="默认按已确认的文档实现并补充测试"></label>
      <label><input type="checkbox" style="width:auto" v-model="repair" :disabled="runningCode"> 测试失败时允许再发送一次源码和失败日志，尝试修复并复测（可能计费）</label>
      <button type="button" class="button secondary" :disabled="runningCode||scanningTech||!runSelection.writable.length&&!runSelection.readOnly.length" @click="scanTechStacks">{{scanningTech?'识别中…':'识别所选目录技术栈'}}</button>
      <div class="tech-stack-notice" v-if="selectedProject?.folders.length">
        <strong>目录技术栈与测试方式</strong>
        <p v-for="folder in selectedProject.folders" :key="folder.id+':'+folder.revision">
          {{folder.name}} · {{techStacks[folder.id+':'+folder.revision]?.Stack.join('、') || '正在识别'}}<br>
          <span>{{techStacks[folder.id+':'+folder.revision]?.AutomaticTest || '扫描完成后显示自动测试能力'}}</span>
          <span v-if="techStacks[folder.id+':'+folder.revision]?.SuggestedCommands.length"> · 建议：{{techStacks[folder.id+':'+folder.revision]?.SuggestedCommands.join('；')}}</span><br>
          <span v-if="techStacks[folder.id+':'+folder.revision]?.Evidence.length">检测依据：{{techStacks[folder.id+':'+folder.revision]?.Evidence.join('、')}}</span>
        </p>
      </div>
      <div class="modal-note">只有点击“识别所选目录技术栈”或开始执行后，工作台才会读取本次选中的目录。编码会向 Codex 发送所选目录的相关源码，直接写入并测试允许编码的目录。失败保留改动，请先备份。未验证的技术栈只给出手动测试建议，不会自动执行项目命令。</div>
      <details v-if="runStages.length" :open="runningCode">
        <summary role="status">{{runningCode?'执行中 · '+runStages.at(-1):previousAttempt?'执行未完成':'执行已结束 · 请核对结果'}}</summary>
        <ol><li v-for="(stage,index) in runStages" :key="index">{{stage}}</li></ol>
      </details>
      <p v-if="previousAttempt&&!runningCode" role="alert">
        上次{{previousAttempt.testOnly?'仅测试':'编码并测试'}}未完成，最后阶段为「{{previousAttempt.stage}}」。
        请先查看时间线并核对已有改动。重试需重新授权，编码可能产生费用。
      </p>
      <pre v-if="runReport" style="white-space:pre-wrap;overflow-wrap:anywhere;max-height:32vh;overflow:auto">{{runReport}}</pre>
      <div class="modal-actions">
        <button v-if="runningCode" type="button" class="button secondary" @click="Desk.StopModel('workspace')">执行中 · 停止</button>
        <template v-else>
          <button type="button" class="text-button" @click="reviewing=executing;executing=null" :disabled="scanningTech">查看时间线与验收</button>
          <button type="button" class="button secondary" :disabled="scanningTech||!runSelection.writable.length&&!runSelection.readOnly.length" @click="runCode(true)">{{previousAttempt?.testOnly?'重新测试':'仅测试'}}</button>
          <button type="submit" class="button primary" :disabled="scanningTech||!runSelection.writable.length">{{previousAttempt&&!previousAttempt.testOnly?'重新编码并测试':'编码并测试'}}</button>
        </template>
      </div>
    </form>
  </div>
  <div v-if="editingTask" class="modal-backdrop">
    <div class="modal-card document-modal"><div class="modal-header"><h2>{{editingTask.id?'任务详情':'新建任务'}}</h2><button class="close-button" :disabled="editor?.busy" @click="editingTask=null;refresh()">×</button></div>
      <p v-if="layoutMessage" role="alert">{{layoutMessage}}</p>
      <TaskDetails ref="editor" :folders="selectedProject?.folders||[]" :generating="generating" @generate="generateLayout" :task="editingTask" :documents="documents" :outline="templateForDocument('技术设计')" @dispatch="openDispatch" @document="doc=>documents=[doc,...documents.filter(d=>d.id!==doc.id||d.version!==doc.version)]" @saved="taskSaved" />
      <details v-if="editingTask.id && selectedProject?.id===editingTask.projectId"><summary>项目引用</summary><TaskReferences :task="editingTask" :project="selectedProject" /></details>
    </div>
  </div>
  <div v-if="exportPreview" class="modal-backdrop" @click.self="exportPreview=undefined">
    <section class="modal-card document-modal" role="dialog" aria-label="周报导出预览">
      <div class="modal-header"><h2>周报导出预览</h2><button class="close-button" @click="exportPreview=undefined">×</button></div>
      <p>仅导出下方内容。原始记录留在本机。已隐藏识别到的本机路径及其后部分文字，请核对敏感信息和正文是否完整。</p>
      <pre style="white-space:pre-wrap;overflow-wrap:anywhere;max-height:48vh;overflow:auto">{{ exportPreview.markdown }}</pre>
      <button class="button secondary" @click="exportPreview=undefined">返回编辑</button>
      <button class="button primary" @click="downloadReport">确认保存 Markdown</button>
    </section>
  </div>
  <div v-if="reviewing" class="modal-backdrop" @click.self="reviewing=null">
    <div class="modal-card document-modal"><div class="modal-header"><h2>验证与追溯</h2><button class="close-button" @click="reviewing=null">×</button></div>
      <TaskReview :task="reviewing" :documents="documents" @run="openRun" @saved="verificationSaved" @configured="commandSaved" />
    </div>
  </div>
  <div v-if="showProjectForm" class="modal-backdrop" @click.self="closeProjectForm">
    <form class="modal-card" @submit.prevent="createProject"><div class="modal-header"><div><div class="eyebrow">{{ editingProject ? '更新项目资料' : '新的工作空间' }}</div><h2>{{ editingProject ? '编辑项目' : '创建项目' }}</h2></div><button class="close-button" type="button" @click="closeProjectForm">×</button></div>
      <label>项目名称<input v-model="projectName" autofocus placeholder="例如：Edict Local Studio" /></label>
      <div class="folder-actions">
        <strong>工作区目录</strong>
        <button type="button" class="button secondary small" @click="addFolder()">手填路径</button>
        <button type="button" class="button secondary small"  :disabled="choosingFolder" @click="chooseFolder()">{{choosingFolder?'选择与识别中…':'＋ 添加文件夹并识别'}}</button>
      </div>
      <p class="modal-note">选择文件夹后仅本次在本机查看文件名和 package.json 依赖，自动填写用途，可修改。不会外发或写入。</p>
      <button type="button" class="nav-more-toggle project-more-toggle" @click="showProjectAdvanced=!showProjectAdvanced">{{showProjectAdvanced?'收起补充信息':'补充项目说明（可选）'}} <span>{{showProjectAdvanced?'⌃':'⌄'}}</span></button>
      <div v-if="showProjectAdvanced" class="project-advanced-fields">
        <label>项目说明<textarea v-model="projectDescription" rows="2" placeholder="项目介绍或补充说明"></textarea></label>
        <label>项目目标<textarea v-model="projectGoal" rows="2" placeholder="项目要解决的问题或预期成果"></textarea></label>
        <label>技术栈<textarea v-model="projectTechStack" rows="2" placeholder="例如：Go、Vue、SQLite"></textarea></label>
        <label>项目约束<textarea v-model="projectConstraints" rows="2" placeholder="兼容性、技术边界、时间或其他限制"></textarea></label>
      </div>
      <div v-for="(folder, index) in projectFolders" :key="folder.id || index" class="folder-row">
        <label>名称<input v-model="folder.name" placeholder="默认使用文件夹名" /></label>
        <label>用途<input v-model="folder.role" list="folder-roles" placeholder="选择或填写" /></label>
        <label class="folder-path">本地路径<input v-model="folder.path" @input="clearSuggestion(folder)" required placeholder="填写完整路径" /></label>
        <div class="folder-actions">
          <button type="button" class="button secondary small"  :disabled="choosingFolder" @click="chooseFolder(folder)">重选并识别</button>
          <button type="button" class="button secondary small" @click="projectFolders.splice(index, 1)">解除关联</button>
        </div>
        <small style="grid-column:1/-1;overflow-wrap:anywhere" v-if="folderHints.has(folder)" role="status">{{folderHints.get(folder)?.role?'识别为'+folderHints.get(folder)?.role+' · ':''}}{{folderHints.get(folder)?.hint}}
          <button type="button" class="text-button" v-if="folderHints.get(folder)?.role&&folderHints.get(folder)?.role!==folder.role" @click="folder.role=folderHints.get(folder)!.role">采用识别结果</button>
        </small>
      </div>
      <datalist id="folder-roles"><option v-for="role in ['设计', '前端', '全栈', '后端', 'SDK', '接口文档']" :key="role" :value="role" /></datalist>
      <div class="modal-note">可关联多个已有文件夹。保存只记录路径，不授予读写权限。填写项目目标后会自动生成一份可编辑的初始需求草稿。解除关联保留原文件。</div>
      <div v-if="errorMessage" class="notice error-notice" role="alert">{{ errorMessage }}</div>
      <div class="modal-actions"><button class="button secondary" type="button" @click="closeProjectForm">取消</button><button class="button primary" type="submit" :disabled="busy||choosingFolder">{{ editingProject ? '保存修改' : '创建项目' }}</button></div>
    </form>
  </div>

  <DispatchDocument ref="dispatcher" v-if="dispatch" :project="dispatch.project" :title="dispatch.title" :description="dispatch.description"
    :outline="templateForDocument('需求规格')" @close="dispatch=null;dispatchStatus=''" @saved="dispatchSaved" @status="dispatchStatus=$event"
    @configure="configuring=true" />
  <div v-if="configuring" class="modal-backdrop">
    <div class="modal-card document-modal">
      <div class="modal-header"><h2>服务设置</h2><button class="close-button" @click="configuring=false">×</button></div>
      <Agents :project-id="selectedProject?.id" :tasks="tasks" :documents="documents" :codex="codex" @detected="codex=$event" />
    </div>
  </div>

  <div v-if="showDocumentForm" class="modal-backdrop" @click.self="showDocumentForm = false">
    <form class="modal-card document-modal" @submit.prevent="reviseDocument ? saveRevision() : createDocument()"><div class="modal-header"><div><div class="eyebrow">{{ selectedProject?.name }}</div><h2>{{ reviseDocument ? '新建规格修订' : '编写需求规格' }}</h2></div><button class="close-button" type="button" @click="showDocumentForm = false">×</button></div>
      <label>文档标题<input v-model="documentTitle" :disabled="!!reviseDocument" autofocus placeholder="例如：导出进度提示" /></label>
      <label>文档类型<select :value="documentKind" :disabled="!!reviseDocument" @change="selectDocumentKind(($event.target as HTMLSelectElement).value)"><option v-for="kind in documentKinds" :key="kind">{{ kind }}</option></select></label>
      <div v-if="['需求规格', '缺陷规格'].includes(documentKind)" class="spec-guidance"><strong>请填写每一节的内容</strong><span>确认前会检查必需章节，研发任务只能绑定符合开工要求的规格。</span></div>
      <label>文档正文<textarea v-model="documentBody" class="spec-editor" rows="14"></textarea></label>
      <div class="modal-note">保存后为草稿。需求规格和缺陷规格需通过章节检查并确认，其他文档类型按普通 Markdown 文档保存。</div>
      <div class="modal-actions"><button class="button secondary" type="button" @click="showDocumentForm = false">取消</button><button class="button primary" type="submit">保存草稿</button></div>
    </form>
  </div>

  <div v-if="showLogForm" class="modal-backdrop" @click.self="showLogForm = false">
    <form class="modal-card" @submit.prevent="saveWorkLog"><div class="modal-header"><div><div class="eyebrow">{{ editingLog ? '编辑手动记录' : '补记一项工作' }}</div><h2>{{ editingLog ? '更新工作记录' : '工作记录' }}</h2></div><button class="close-button" type="button" @click="showLogForm = false">×</button></div>
      <label>记录类型<select v-model="logCategory"><option value="meeting">会议</option><option value="support">临时支持</option><option value="other">其他工作</option></select></label>
      <label>工作内容<textarea v-model="logSummary" rows="4" autofocus placeholder="简要记录做了什么、产出了什么或后续要跟进什么"></textarea></label>
      <label>发生日期<input v-model="logDate" type="date" required /></label>
      <label>关联项目<select v-model="logProject"><option value="">无项目，作为杂项</option><option v-for="project in projects" :key="project.id" :value="project.id">{{ project.name }}</option></select></label>
      <div class="modal-actions"><button class="button secondary" type="button" @click="showLogForm = false">取消</button><button class="button primary" type="submit">保存记录</button></div>
    </form>
  </div>
</template>


