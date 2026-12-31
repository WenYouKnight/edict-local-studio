import type { Task } from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'

/** 首页按下一步操作分组，每个未完成任务只计一次。 */
export const queueLabels = {
  blocked: '需处理阻塞',
  review: '待验收',
  in_progress: '进行中',
  ready: '待办与待整理',
} as const

export type QueueGroup = keyof typeof queueLabels

/** 只统计当前项目，优先展示阻塞和验收，同组按截止日期排序。 */
export function projectQueue(tasks: Task[], projectId: string) {
  const groups: Record<QueueGroup, Task[]> = {blocked: [], review: [], in_progress: [], ready: []}
  let done = 0
  for (const task of tasks) {
    if (task.projectId !== projectId) continue
    switch (task.status) {
      case 'done': done++; break
      case 'blocked':
      case 'review':
      case 'in_progress': groups[task.status].push(task); break
      case 'needs_info':
      case 'ready': groups.ready.push(task); break
    }
  }
  const all = Object.values(groups).flatMap(items =>
    items.sort((a,b) => (a.details.due || '9999-12-31').localeCompare(b.details.due || '9999-12-31'))
  )
  return {groups, all, done, total: done + all.length}
}
