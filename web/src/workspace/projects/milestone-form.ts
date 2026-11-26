import { wallClock } from '../attendance-api'
import type { MilestoneStatus, ProjectMilestone } from '../projects-api'

export interface MilestoneFormValues {
  title: string
  description_md: string
  due_at: string
  status: MilestoneStatus
}

export function emptyMilestoneForm(): MilestoneFormValues {
  return { title: '', description_md: '', due_at: '', status: 'todo' }
}

export function milestoneFormFromItem(m: ProjectMilestone, tz: string | null): MilestoneFormValues {
  return {
    title: m.title,
    description_md: m.description_md,
    due_at: m.due_at && tz ? wallClock(m.due_at, tz) : '',
    status: m.status,
  }
}
