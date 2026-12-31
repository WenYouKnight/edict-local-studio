import test from 'node:test'
import assert from 'node:assert/strict'
import {projectQueue} from '../src/taskQueue.ts'

const task=(status,due='',projectId='a')=>({status,projectId,details:{due}})
test('首页只统计当前项目，阻塞与待验收均未完成',()=>{
 const tasks=['ready','in_progress','blocked','review','needs_info','done'].map(s=>task(s))
 const result=projectQueue([...tasks,task('done','','b'),task('blocked','','b')],'a')
 assert.equal(result.total,6)
 assert.equal(result.done,1)
 assert.deepEqual(result.all.map(t=>t.status),['blocked','review','in_progress','ready','needs_info'])
 assert.equal(result.groups.ready.length,2)
 assert.equal(projectQueue(tasks,'b').total,0)
})
test('同组按截止日排列，未设置日期排在末尾，保留看板原顺序',()=>{
 const tasks=[task('ready'),task('ready','2027-02-01'),task('ready','2027-01-01')]
 assert.deepEqual(projectQueue(tasks,'a').all,[tasks[2],tasks[1],tasks[0]])
 assert.equal(tasks[0].details.due,'')
})
