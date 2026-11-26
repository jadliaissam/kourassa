// Pill tones and small rules of the project screens (professor and student).
import type { BadgeTone } from '../../ui/Badge'
import type { MeetingState, MilestoneStatus, ProjectKind, ProjectMilestone, ProjectState } from '../projects-api'

export const KIND_TONE: Record<ProjectKind, BadgeTone> = {
  pfe: 'accent',
  internship: 'cyan',
  project: 'blue',
}

export const STATE_TONE: Record<ProjectState, BadgeTone> = {
  active: 'success',
  completed: 'neutral',
  archived: 'warning',
}

export const MILESTONE_TONE: Record<MilestoneStatus, BadgeTone> = {
  todo: 'neutral',
  in_progress: 'accent',
  done: 'success',
}

export const MEETING_TONE: Record<MeetingState, BadgeTone> = {
  scheduled: 'accent',
  held: 'success',
  cancelled: 'neutral',
}

export function isMilestoneOverdue(m: ProjectMilestone, now: number = Date.now()): boolean {
  return m.status !== 'done' && m.due_at !== null && new Date(m.due_at).getTime() < now
}
