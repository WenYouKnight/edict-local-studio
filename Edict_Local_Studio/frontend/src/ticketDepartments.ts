export type DepartmentRole = { department: string }
export type DepartmentTicket = { department: string }

const commonDepartments = ['调研','数据分析','内容与文档','设计','运营','行政','工程','质量审核']

export function departmentSuggestions(roles: DepartmentRole[], tickets: DepartmentTicket[], draftDepartment: string): string[] {
  return Array.from(new Set([
    ...commonDepartments,
    ...roles.map(role => role.department),
    ...tickets.map(ticket => ticket.department),
    draftDepartment,
  ].map(value => value.trim()).filter(Boolean))).sort((a,b)=>a.localeCompare(b,'zh-CN'))
}
