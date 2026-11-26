import { wallClock } from '../attendance-api'
import type { MeetingState, ProjectMeeting } from '../projects-api'

export interface MeetingFormValues {
  title: string
  scheduled_at: string
  location: string
  agenda_md: string
  minutes_md: string
  state: MeetingState
}

export function emptyMeetingForm(): MeetingFormValues {
  return { title: '', scheduled_at: '', location: '', agenda_md: '', minutes_md: '', state: 'scheduled' }
}

export function meetingFormFromItem(m: ProjectMeeting, tz: string | null): MeetingFormValues {
  return {
    title: m.title,
    scheduled_at: tz ? wallClock(m.scheduled_at, tz) : '',
    location: m.location,
    agenda_md: m.agenda_md,
    minutes_md: m.minutes_md,
    state: m.state,
  }
}
