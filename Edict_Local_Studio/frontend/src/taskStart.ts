export function nextStep(hasSpec:boolean, details:{question:string, impact:string, designId:string}){
  if(!hasSpec) return '补充需求'
  if(details.question) return '解决待决问题'
  if(!details.impact) return '选择改动范围'
  if(details.impact==='design' && !details.designId) return '选择技术设计'
  return ''
}

export function suggestsDevelopment(text:string){
  if(/周报|总结|解释|分析|需求文档|需求规格|写一份|不要改|只读|怎么|如何/.test(text))return false
  return /修复|修正|实现|新增|添加|增加|改成|修改|开发|重构|优化|补充测试|\b(fix|implement|refactor|add)\b/i.test(text)
}

export function developmentPrompt(goal:string){
  return '只起草一份 Markdown 需求规格。依次使用一级标题“目标与背景”“范围与约束”“预期行为”“验收标准”，每节须有正文，验收标准逐条列出。影响开发的未决问题单独以 [待决策] 开头，勿自行决定。不要代码围栏。\n用户目标：'+goal
}

export function workspaceSelection(modes:Record<string,string>){
  const keys=Object.keys(modes)
  return {writable:keys.filter(k=>modes[k]==='write'),readOnly:keys.filter(k=>modes[k]==='read')}
}

export function restoreWorkspaceModes(keys:string[],previous:Record<string,string>|undefined,singleFolder:boolean){
  return Object.fromEntries(keys.map(key=>[key,previous?.[key]|| (singleFolder?'write':'')]))
}
