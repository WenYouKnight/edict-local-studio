import type { Document,Folder } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'

/** Matches the workspace roles accepted by the local development service. */
export function clientFolder(f:Pick<Folder,'role'>){
 return /前端|全栈|^(frontend|web|fullstack)$/i.test(f.role.trim())
}

/** Suggest a preview for visible changes even when no client workspace is linked. */
export function needsLayout(text:string){
 const positive=text.replace(/(?:无需|不涉及|不修改|不改动?|不含|不做|无)(?:任何|现有|新增|修改)?(?:前端|页面|界面|布局|UI)+(?:改动|变更|开发|调整)?/gi,'')
 return /页面|界面|前端|布局|弹窗|表单|按钮|抽屉|导航栏|交互设计|样式|组件库|网页|\b(ui|ux|frontend|layout|css|vue|react)\b/i.test(positive)
}

/** Newest preview first, scoped to one project and exact requirement revision. */
export function layouts(docs:Document[],spec:Document){
 return docs.filter(d=>d.kind==='页面原型'&&d.projectId===spec.projectId&&d.title===spec.id+':v'+spec.version).sort((a,b)=>b.version-a.version)
}
