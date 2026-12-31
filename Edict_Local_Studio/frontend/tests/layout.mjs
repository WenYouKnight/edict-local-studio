import test from 'node:test'
import assert from 'node:assert/strict'
import {needsLayout,layouts,clientFolder} from '../src/layout.ts'
test('页面改动与纯接口需求分流',()=>{
 for(const s of ['新增用户页面','调整登录表单','调整 UI'])assert.ok(needsLayout(s))
 for(const s of ['后端调整库存接口，不涉及前端','无需页面改动','修复数据库查询'])assert.ok(!needsLayout(s))
 assert.ok(clientFolder({role:'全栈'}))
 assert.ok(!clientFolder({role:'后端'}))
})
test('原型仅按当前项目与需求版本匹配',()=>{
 const doc={kind:'页面原型',projectId:'p',title:'a:v2',version:1}
 assert.deepEqual(layouts([doc,{...doc,version:2},{...doc,title:'a:v1'},{...doc,projectId:'other'}],{projectId:'p',id:'a',version:2}).map(d=>d.version),[2,1])
})
