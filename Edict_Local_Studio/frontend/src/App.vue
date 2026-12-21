<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type { Document, Folder, Project, Task, WorkLog, WeeklyReport } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'

import BusinessFlow from './BusinessFlow.vue'
import TaskReview from './TaskReview.vue'
import TaskDetails from './TaskDetails.vue'
import Tickets from './Tickets.vue'
import Agents from './Agents.vue'
import DataSettings from './DataSettings.vue'
import TaskReferences from './TaskReferences.vue'
const codex=ref('')
const checkingDocument=ref<Document|null>(null)
const ticketSource=ref<WorkLog|null>(null)
const editingTask=ref<Task|null>(null)
async function taskSaved(){
  editingTask.value=null
  await refresh()
  setMessage('任务已更新',true)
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

type Page = 'overview' | 'board' | 'specs' | 'flow' | 'tickets' | 'logs' | 'reports' | 'settings' | 'agents' | 'verification'

const page = ref<Page>('overview')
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
const showTaskForm = ref(false)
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
const taskTitle = ref('')
const taskDescription = ref('')
const taskDocumentId = ref('')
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
function confirmedSpec(item:Document){return item.status==='confirmed' && ['需求规格','缺陷规格'].includes(item.kind)}
const confirmedDocuments = computed(() => latestDocuments.value.filter(confirmedSpec))
const confirmedDocumentVersions = computed(() => documents.value.filter(confirmedSpec))
const activeTaskCount = computed(() => tasks.value.filter(item => !['done', 'blocked'].includes(item.status)).length)
const logCategoryLabels: Record<string, string> = { meeting: '会议', support: '临时支持', other: '其他工作', progress: '任务进展', delivery: '已验收交付', risk: '风险与阻塞' }
const pageLabels: Record<Page, string> = { overview: '总览', board: '任务看板', specs: '需求文档', flow: '业务流程图', tickets:'独立工单', logs: '工作记录', reports: '周报', settings: '设置', agents:'AI 协作', verification:'测试与验证' }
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
  }
}

function clearProject(){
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
  const [projectTasks, projectDocuments] = await Promise.all([
    Desk.ListTasks(project.id),
    Desk.ListDocuments(project.id),
  ])
  if(selectedProject.value?.id!==project.id)return
  tasks.value = projectTasks ?? []
  documents.value = projectDocuments ?? []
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
function downloadReport(){
  if(!exportPreview.value)return
  try {
    const blob = new Blob([exportPreview.value.markdown], { type: 'text/markdown;charset=utf-8' })
    const link = document.createElement('a')
    link.href = URL.createObjectURL(blob)
    link.download = exportPreview.value.name
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(link.href), 0)
    exportPreview.value=undefined
    setMessage('已请求保存周报 Markdown', true)
  } catch (error) {
    setMessage(String(error))
  }
}

function exportDocument(spec: Document) {
  const markdown = `# ${spec.title}\n\n- 类型：${spec.kind}\n- 版本：v${spec.version}\n- 状态：${spec.status === 'confirmed' ? '已确认' : '草稿'}\n\n${spec.body.trim()}\n`
  const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' })
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob)
  const safeTitle = spec.title.replace(/[<>:"/\\|?*\x00-\x1F]/g, '-').trim() || '需求文档'
  link.download = `${safeTitle}-v${spec.version}.md`
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(link.href), 0)
  setMessage(`已导出 ${spec.title} v${spec.version}`, true)
}

async function openReportSources(report: WeeklyReport) {
  activeReport.value = null
  logStart.value = report.startDate
  logEnd.value = report.endDate
  logProjectId.value = report.projectId ?? ''
  page.value = 'logs'
  try { await loadWorkLogs() } catch (error) { setMessage(String(error)) }
}

function addFolder(path = '') {
  projectFolders.value.push({ id: '', name: '', role: '', path, revision: 0 })
}

async function chooseFolder(folder?: Folder) {
  try {
    const path = await Desk.ChooseFolder()
    if (!path) return
    if (folder) folder.path = path
    else addFolder(path)
  } catch (error) {
    setMessage(String(error))
  }
}

async function createProject() {
  if (!projectName.value.trim()) return setMessage('请先填写项目名称')
  const isEditing = Boolean(editingProject.value)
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
  showProjectForm.value = true
}

function closeProjectForm() {
  showProjectForm.value = false
  editingProject.value = null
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

async function confirmDocument(document: Document) {
  if(checkingDocument.value!==document){checkingDocument.value=document;return}
  try {
    await Desk.ConfirmDocument(document.id, document.version)
    checkingDocument.value=null
    if (selectedProject.value) await selectProject(selectedProject.value)
    setMessage('文档版本已确认', true)
  } catch (error) {
    setMessage(String(error))
  }
}

async function createTask() {
  if (!selectedProject.value || !taskTitle.value.trim()) return setMessage('请填写任务标题')
  try {
    const selectedDocument = confirmedDocuments.value.find(item => item.id === taskDocumentId.value)
    const created=await Desk.CreateTask(selectedProject.value.id, taskTitle.value, taskDescription.value, taskDocumentId.value, selectedDocument?.version ?? 0)
    await selectProject(selectedProject.value)
    taskTitle.value = ''
    taskDescription.value = ''
    taskDocumentId.value = ''
    showTaskForm.value = false
    page.value = 'board'
    editingTask.value=tasks.value.find(t=>t.id===created.id) ?? null
    setMessage('任务已加入看板', true)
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

async function rebindTask(task: Task, value: string) {
  const separator = value.lastIndexOf('|')
  if (separator < 1) return
  const documentId = value.slice(0, separator)
  const version = Number(value.slice(separator + 1))
  const document = documents.value.find(item => item.id === documentId && item.version === version)
  if (!document || !window.confirm(`将“${task.title}”重新绑定到“${document.title} v${version}”？旧版本绑定会保留在任务历史中。`)) {
    if (selectedProject.value) await selectProject(selectedProject.value)
    return
  }
  try {
    await Desk.RebindTaskDocument(task.id, documentId, version)
    if (selectedProject.value) await selectProject(selectedProject.value)
    setMessage(`任务已绑定到规格 v${version}`, true)
  } catch (error) {
    if (selectedProject.value) await selectProject(selectedProject.value)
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

function documentLabel(id: string) {
  return documents.value.find(item => item.id === id)?.title ?? '规格文档'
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
        <div class="brand-mark">E</div>
        <div><div class="brand-name">Edict</div><div class="brand-subtitle">LOCAL STUDIO</div></div>
        <span class="local-dot" title="数据保存在本机"></span>
      </div>

      <div class="nav-label">工作空间</div>
      <button class="nav-item" :class="{ active: page === 'overview' }" @click="page = 'overview'">
        <span class="nav-icon">⌂</span><span>总览</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'board' }" @click="page = 'board'">
        <span class="nav-icon">▦</span><span>任务看板</span><span v-if="activeTaskCount" class="nav-count">{{ activeTaskCount }}</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'specs' }" @click="page = 'specs'">
        <span class="nav-icon">▤</span><span>需求文档</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'flow' }" @click="page = 'flow'">
        <span class="nav-icon">⑂</span><span>业务流程图</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'verification' }" @click="page='verification'"><span class="nav-icon">✓</span><span>测试与验证</span></button>
      <button class="nav-item" :class="{ active: page === 'agents' }" @click="page='agents'"><span class="nav-icon">✧</span><span>AI 协作</span></button>
      <button class="nav-item" :class="{ active: page === 'tickets' }" @click="ticketSource=null;page='tickets'">
        <span class="nav-icon">☷</span><span>独立工单</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'logs' }" @click="page = 'logs'">
        <span class="nav-icon">✎</span><span>工作记录</span>
      </button>
      <button class="nav-item" :class="{ active: page === 'reports' }" @click="page = 'reports'">
        <span class="nav-icon">▧</span><span>周报</span>
      </button>
      <div class="nav-label projects-label">项目</div>
      <div class="project-list">
        <button v-for="project in projects" :key="project.id" class="project-nav" :class="{ selected: selectedProject?.id === project.id }" @click="selectProject(project); page = 'board'">
          <span class="project-color">{{ project.name.slice(0, 1).toUpperCase() }}</span><span class="project-nav-name">{{ project.name }}</span>
        </button>
        <button class="add-project-nav" @click="startNewProject"><span>＋</span> 新建项目</button>
      </div>

      <div class="sidebar-bottom">
        <button class="nav-item" :class="{ active: page === 'settings' }" @click="page = 'settings'">
          <span class="nav-icon">⚙</span><span>设置</span>
        </button>
        <div class="profile-row"><div class="profile-avatar">你</div><div><div class="profile-name">本地用户</div><div class="profile-status">个人工作空间</div></div><span class="profile-more">···</span></div>
      </div>
    </aside>

    <main class="main-area">
      <header class="topbar">
        <div class="breadcrumbs"><span>Edict Local Studio</span><span class="crumb-sep">/</span><strong>{{ pageLabels[page] }}</strong></div>
        <div class="topbar-actions"><span class="sync-status"><i></i> 本地数据已保存</span><button class="icon-button" aria-label="刷新" @click="refresh">↻</button><div class="top-avatar">你</div></div>
      </header>

      <section class="content-area">
        <div v-if="errorMessage" class="notice error-notice">{{ errorMessage }}</div>
        <div v-if="successMessage" class="notice success-notice">{{ successMessage }}</div>

        <template v-if="page === 'overview'">
          <div class="page-heading"><div><div class="eyebrow">你的个人研发空间</div><h1>早上好，今天继续推进一点点。</h1><p>把想法变成清晰的需求，再按确认过的文档逐步交付。</p></div><button class="button primary" @click="startNewProject"><span>＋</span> 新建项目</button></div>
          <div class="summary-grid">
            <article class="summary-card"><div class="summary-top"><span>活跃项目</span><span class="summary-icon blue-icon">▦</span></div><strong>{{ projects.length }}</strong><small>本机管理的项目</small></article>
            <article class="summary-card"><div class="summary-top"><span>待处理任务</span><span class="summary-icon violet-icon">◷</span></div><strong>{{ activeTaskCount }}</strong><small>跨项目任务总数</small></article>
            <article class="summary-card"><div class="summary-top"><span>待确认规格</span><span class="summary-icon amber-icon">✎</span></div><strong>{{ documents.filter(doc => doc.status === 'draft').length }}</strong><small>当前项目的草稿</small></article>
            <article class="summary-card privacy-card"><div class="summary-top"><span>本地优先</span><span class="summary-icon green-icon">⌂</span></div><strong class="privacy-value">数据留在本机</strong><small>AI 执行前会显示权限范围</small></article>
          </div>
          <div class="section-heading"><div><h2>最近项目</h2><p>选择项目查看需求、规格版本和任务进度。</p></div><button class="text-button" @click="startNewProject">＋ 添加项目</button></div>
          <div v-if="projects.length" class="project-grid">
            <article v-for="project in projects" :key="project.id" class="project-card" @click="selectProject(project); page = 'board'">
              <div class="project-card-top"><span class="project-color large-color">{{ project.name.slice(0, 1).toUpperCase() }}</span><button class="more-button" aria-label="归档项目" @click.stop="archiveProject(project)">···</button></div>
              <h3>{{ project.name }}</h3><p>{{ project.goal || project.description || '还没有项目目标。添加目标和约束，帮助任务保持清晰。' }}</p>
              <div class="project-card-footer"><span class="mini-count">{{ tasks.filter(task => task.projectId === project.id && task.status !== 'done').length }} 个进行中任务</span><span>打开项目 <b>→</b></span></div>
            </article>
            <button class="project-card new-project-card" @click="startNewProject"><span class="new-project-plus">＋</span><strong>创建新项目</strong><small>从已确认的需求开始</small></button>
          </div>
          <div v-else class="empty-state"><div class="empty-art">▤</div><h3>先创建一个项目</h3><p>将项目目标和代码目录整理到同一个本地工作区。</p><button class="button primary" @click="startNewProject">创建第一个项目</button></div>
        </template>

        <template v-else-if="page === 'board'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">{{ selectedProject?.name || '选择一个项目' }}</div><h1>任务看板</h1><p>每项研发任务都要绑定已确认的需求规格才能开始实现。</p></div><button class="button primary" :disabled="!selectedProject" @click="showTaskForm = true"><span>＋</span> 新建任务</button></div>
          <div v-if="!selectedProject" class="empty-state"><div class="empty-art">▦</div><h3>选择一个项目开始</h3><p>从侧边栏选择项目，或先创建一个新项目。</p><button class="button primary" @click="startNewProject">新建项目</button></div>
          <div v-else class="board-wrap"><div class="board-toolbar"><span><i class="tiny-check"></i> {{ tasks.length }} 项任务</span><span>规格检查已启用</span></div><div class="board-grid">
            <section v-for="column in columns" :key="column.id" class="board-column" @dragover.prevent @drop.prevent="dragging && dragging.status!==column.id && moveTask(dragging,column.id)">
              <div class="column-heading"><span class="column-dot" :class="column.tone"></span><h2>{{ column.title }}</h2><span class="column-count">{{ tasks.filter(task => task.status === column.id).length }}</span></div>
              <div class="task-stack">
                <article v-for="task in tasks.filter(item => item.status === column.id)" :key="task.id" class="task-card" draggable="true" @dragstart="dragging=task" @dragend="dragging=null">
                  <div class="task-card-top"><span class="task-type">研发任务</span><span class="task-priority">{{ task.status === 'blocked' ? '阻塞' : task.status === 'done' ? '已验收' : task.details.priority }}</span></div>
                  <p v-if="task.details.tags || task.details.due">{{task.details.tags}} {{task.details.due}}</p>
                  <p v-if="task.status!=='done'">{{task.details.question || (!task.details.impact ? '待确认改动范围' : task.details.impact==='design' && !task.details.designId ? '待绑定技术设计' : '')}}</p>
                  <h3>{{ task.title }}</h3><p v-if="task.description">{{ task.description }}</p>
                  <p v-if="task.details.owner">{{task.details.department}} / {{task.details.owner}}</p>
                  <div class="task-spec" :class="{ missing: !task.documentId }"><span>▤</span> {{ task.documentId ? documentLabel(task.documentId) + ' · v' + task.documentVersion : '等待需求规格' }}</div>
                  <select class="task-spec-select" :value="task.documentId ? `${task.documentId}|${task.documentVersion}` : ''" :aria-label="`重新绑定 ${task.title} 的需求规格`" @change="rebindTask(task, ($event.target as HTMLSelectElement).value)"><option value="" disabled>{{ task.documentId ? '更换已确认规格版本' : '绑定已确认规格' }}</option><option v-for="version in confirmedDocumentVersions" :key="`${version.id}-${version.version}`" :value="`${version.id}|${version.version}`">{{ version.title }} · v{{ version.version }}</option></select>
                  <details v-if="task.documentBindings?.length" class="task-binding-history"><summary>规格绑定历史 · {{ task.documentBindings.length }}</summary><span v-for="binding in task.documentBindings" :key="`${binding.documentId}-${binding.version}`">{{ binding.title }} · v{{ binding.version }}</span></details>
                  <button class="text-button" @click="editingTask=task">任务详情与开工检查</button>
                  <button class="text-button" @click="reviewing=task">验证证据与时间线</button>
                  <div class="task-card-bottom"><span>{{ formatDate(task.updatedAt) }}</span><select :value="task.status" aria-label="更改任务状态" @change="moveTask(task, ($event.target as HTMLSelectElement).value); ($event.target as HTMLSelectElement).value=task.status"><option v-for="next in columns" :key="next.id" :value="next.id">移至 {{ next.title }}</option></select></div>
                </article>
                <button v-if="column.id === 'needs_info' && tasks.filter(task => task.status === column.id).length === 0" class="add-task-card" :disabled="!selectedProject" @click="showTaskForm = true">＋ 添加任务</button>
                <div v-if="tasks.filter(task => task.status === column.id).length === 0 && column.id !== 'needs_info'" class="column-empty">暂无任务</div>
              </div>
            </section>
          </div></div>
        </template>

        <template v-else-if="page === 'specs'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">需求先确认，再开始开发</div><h1>需求文档</h1><p>已确认的版本不可覆盖。修订会保留旧版本供任务追溯。</p></div><button class="button primary" :disabled="!selectedProject" @click="startNewDocument"><span>＋</span> 新建规格</button></div>
          <div v-if="!selectedProject" class="empty-state"><div class="empty-art">▤</div><h3>先选择一个项目</h3><p>规格文档与项目绑定，便于后续任务准确引用。</p></div>
          <div v-else-if="documents.length" class="document-list">
            <article v-for="document in documents" :key="`${document.id}-${document.version}`" class="document-card">
              <div class="document-icon">▤</div><div class="document-main"><div class="document-title-row"><h3>{{ document.title }}</h3><span class="version-pill">v{{ document.version }}</span><span class="status-pill" :class="document.status">{{ document.status === 'confirmed' ? '已确认' : '草稿' }}</span></div><div class="document-meta">{{ document.kind }} <span>·</span> 更新于 {{ formatDate(document.confirmedAt || document.createdAt) }}</div><p class="document-preview">{{ document.body.slice(0, 200) }}</p></div>
              <div class="document-actions"><button class="button secondary small" @click="exportDocument(document)">导出 Markdown</button><button v-if="document.status === 'confirmed'" class="button secondary small" @click="startRevision(document)">从此版新建修订</button><button v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) === document.version" class="button secondary small" @click="startRevision(document)">继续编辑</button><button v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) === document.version" class="button primary small" @click="confirmDocument(document)">确认版本</button><button v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) !== document.version" class="button secondary small" @click="startRevision(document)">恢复为新修订</button><span v-if="document.status === 'draft' && latestVersionByDocument.get(document.id) !== document.version" class="document-meta">旧版本保留不变</span></div>
            </article>
          </div>
          <div v-else class="empty-state"><div class="empty-art">✎</div><h3>先把需求写清楚</h3><p>创建包含目标、范围、预期行为和验收标准的规格，确认后任务才能开工。</p><button class="button primary" @click="startNewDocument">编写需求规格</button></div>
        </template>

        <template v-else-if="page==='verification'">
          <div class="page-heading compact-heading"><div><div class="eyebrow">{{ selectedProject?.name }}</div><h1>测试与验证</h1><p>按任务绑定的规格检查产物，失败项会同步计入周报风险。</p></div></div>
          <div class="board-toolbar" v-if="tasks.length"><label>研发任务
            <select v-model="testTaskId"><option value="">选择任务</option><option v-for="t in tasks" :key="t.id" :value="t.id">{{t.title}} · {{defaults.find(d=>d.id===t.status)?.title}}</option></select>
          </label></div>
          <TaskReview v-if="testTask" :key="testTask.id+testTask.updatedAt" :initial-item="configuredItem" :task="testTask" :documents="documents" @saved="verificationSaved" @configured="commandSaved" />
          <div v-else class="empty-state"><h3>{{tasks.length?'选择任务查看验收项和历史结果':'请先选择项目并创建研发任务'}}</h3><button class="button" @click="page='board'">任务看板</button></div>
        </template>
        <template v-else-if="page === 'flow'">
          <BusinessFlow v-if="selectedProject" :key="selectedProject.id" :project="selectedProject" :documents="documents" @log="logFlow" />
          <div v-else class="empty-state"><h3>请先从侧边栏选择项目</h3></div>
        </template>
        <Agents v-else-if="page==='agents'" :key="selectedProject?.id" :project-id="selectedProject?.id" :tasks="tasks" :documents="documents" :codex="codex" @changed="refresh" />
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
          <section class="settings-card"><div><h2>应用数据目录</h2><p>SQLite 数据库保存在此目录。</p></div><code>{{ dataDirectory }}</code></section>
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
        <button class="button primary" @click="confirmDocument(checkingDocument)">已核对全文，确认版本</button>
      </div>
      <p v-if="errorMessage" role="alert">{{errorMessage}}</p>
    </div>
  </div>
  <div v-if="editingTask" class="modal-backdrop" @click.self="editingTask=null">
    <div class="modal-card document-modal"><div class="modal-header"><h2>任务详情与开工检查</h2><button class="close-button" @click="editingTask=null">×</button></div>
      <TaskDetails :task="editingTask" :documents="documents" @saved="taskSaved" />
      <TaskReferences v-if="selectedProject?.id===editingTask.projectId" :task="editingTask" :project="selectedProject" />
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
      <TaskReview :task="reviewing" :documents="documents" @saved="verificationSaved" @configured="commandSaved" />
    </div>
  </div>
  <div v-if="showProjectForm" class="modal-backdrop" @click.self="closeProjectForm">
    <form class="modal-card" @submit.prevent="createProject"><div class="modal-header"><div><div class="eyebrow">{{ editingProject ? '更新项目资料' : '新的工作空间' }}</div><h2>{{ editingProject ? '编辑项目' : '创建项目' }}</h2></div><button class="close-button" type="button" @click="closeProjectForm">×</button></div>
      <label>项目名称<input v-model="projectName" autofocus placeholder="例如：Edict Local Studio" /></label>
      <label>项目说明<textarea v-model="projectDescription" rows="3" placeholder="项目介绍或补充说明"></textarea></label>
      <label>项目目标<textarea v-model="projectGoal" rows="3" placeholder="项目要解决的问题或预期成果"></textarea></label>
      <label>技术栈<textarea v-model="projectTechStack" rows="2" placeholder="例如：Go、Vue、SQLite"></textarea></label>
      <label>项目约束<textarea v-model="projectConstraints" rows="3" placeholder="兼容性、技术边界、时间或其他限制"></textarea></label>
      <div class="folder-actions">
        <strong>工作区目录 · {{ projectFolders.length }}</strong>
        <button type="button" class="button secondary small" @click="addFolder()">手填路径</button>
        <button type="button" class="button secondary small" @click="chooseFolder()">＋ 添加文件夹</button>
      </div>
      <div v-for="(folder, index) in projectFolders" :key="folder.id || index" class="folder-row">
        <label>名称<input v-model="folder.name" placeholder="默认使用文件夹名" /></label>
        <label>用途<input v-model="folder.role" list="folder-roles" placeholder="选择或填写" /></label>
        <label class="folder-path">本地路径<input v-model="folder.path" required placeholder="填写完整路径" /></label>
        <div class="folder-actions">
          <button type="button" class="button secondary small" @click="chooseFolder(folder)">重新定位</button>
          <button type="button" class="button secondary small" @click="projectFolders.splice(index, 1)">解除关联</button>
        </div>
      </div>
      <datalist id="folder-roles"><option v-for="role in ['设计', '前端', '后端', 'SDK', '接口文档']" :key="role" :value="role" /></datalist>
      <div class="modal-note">可关联多个已有文件夹。保存只记录路径，不授予读写权限。解除关联保留原文件。</div>
      <div v-if="errorMessage" class="notice error-notice" role="alert">{{ errorMessage }}</div>
      <div class="modal-actions"><button class="button secondary" type="button" @click="closeProjectForm">取消</button><button class="button primary" type="submit" :disabled="busy">{{ editingProject ? '保存修改' : '创建项目' }}</button></div>
    </form>
  </div>

  <div v-if="showTaskForm" class="modal-backdrop" @click.self="showTaskForm = false">
    <form class="modal-card" @submit.prevent="createTask"><div class="modal-header"><div><div class="eyebrow">{{ selectedProject?.name }}</div><h2>创建研发任务</h2></div><button class="close-button" type="button" @click="showTaskForm = false">×</button></div>
      <label>任务标题<input v-model="taskTitle" autofocus placeholder="描述一个可独立验收的改动" /></label>
      <label>任务说明<textarea v-model="taskDescription" rows="3" placeholder="补充实现范围或背景"></textarea></label>
      <label>已确认的需求规格<select v-model="taskDocumentId"><option value="">暂不关联，任务会停留在“待补充规格”</option><option v-for="document in confirmedDocuments" :key="document.id" :value="document.id">{{ document.title }} · v{{ document.version }}</option></select></label>
      <div class="modal-note">不关联已确认规格的任务无法进入待办或开始实现。</div>
      <div class="modal-actions"><button class="button secondary" type="button" @click="showTaskForm = false">取消</button><button class="button primary" type="submit">创建任务</button></div>
    </form>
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
