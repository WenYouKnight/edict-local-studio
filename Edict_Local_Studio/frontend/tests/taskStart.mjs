import test from 'node:test'
import assert from 'node:assert/strict'
import {nextStep,suggestsDevelopment,developmentPrompt,workspaceSelection,restoreWorkspaceModes} from '../src/taskStart.ts'

test('开发建议可起草可确认的规格，问答和周报保留文本入口',()=>{
 for(const goal of ['修复购物车计算','增加商品搜索','fix Calc'])assert.ok(suggestsDevelopment(goal))
 for(const goal of ['总结本周修复记录','如何实现搜索','写一份开发周报','分析现有代码'])assert.equal(suggestsDevelopment(goal),false)
 const prompt=developmentPrompt('修复购物车计算')
 for(const text of ['目标与背景','范围与约束','预期行为','验收标准','[待决策]','修复购物车计算'])assert.ok(prompt.includes(text))
})

test('工作区保留修订号并区分读写、只读与未授权',()=>{
 assert.deepEqual(workspaceSelection({'a:1':'write','b:2':'read','c:1':'','d:3':'write'}),{writable:['a:1','d:3'],readOnly:['b:2']})
})

test('重复打开任务时预填上次目录选择，首次多目录仍为空',()=>{
 assert.deepEqual(restoreWorkspaceModes(['a:1','b:2'],undefined,false),{'a:1':'','b:2':''})
 assert.deepEqual(restoreWorkspaceModes(['a:1','b:2'],{'a:1':'write','b:2':'read'},false),{'a:1':'write','b:2':'read'})
})

test('任务每次只提示一个开工条件',()=>{
 const d={impact:'',question:'',designId:''}
 assert.equal(nextStep(false,d),'补充需求')
 assert.equal(nextStep(true,d),'选择改动范围')
 d.impact='simple'
 assert.equal(nextStep(true,d),'')
 d.impact='design'
 assert.equal(nextStep(true,d),'选择技术设计')
 d.designId='approved'
 assert.equal(nextStep(true,d),'')
 d.question='迁移时间？'
 assert.equal(nextStep(true,d),'解决待决问题')
})
