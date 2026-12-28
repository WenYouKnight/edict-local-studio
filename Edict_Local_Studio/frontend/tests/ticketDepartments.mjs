import test from 'node:test'
import assert from 'node:assert/strict'
import {departmentSuggestions} from '../src/ticketDepartments.ts'

test('部门建议包含通用领域、已有角色、工单和当前输入并去重',()=>{
  const departments=departmentSuggestions(
    [{department:'客服'},{department:'客服'}],
    [{department:'内容与文档'},{department:'渠道运营'}],
    '  社区运营  ',
  )
  for(const name of ['调研','数据分析','内容与文档','设计','运营','行政','工程','质量审核','客服','渠道运营','社区运营'])assert.ok(departments.includes(name))
  assert.equal(departments.filter(name=>name==='客服').length,1)
  assert.equal(departments.includes(''),false)
})
