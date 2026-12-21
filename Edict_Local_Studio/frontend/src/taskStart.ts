export function nextStep(hasSpec:boolean, details:{question:string, impact:string, designId:string}){
  if(!hasSpec) return '补充需求'
  if(details.question) return '解决待决问题'
  if(!details.impact) return '选择改动范围'
  if(details.impact==='design' && !details.designId) return '选择技术设计'
  return ''
}
