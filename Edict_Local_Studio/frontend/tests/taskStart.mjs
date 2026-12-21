import test from 'node:test'
import assert from 'node:assert/strict'
import {nextStep} from '../src/taskStart.ts'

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
