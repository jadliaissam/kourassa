// A stored quiz as the settings request takes it (UX8-T03).
import { wallClock } from './attendance-api'
import type { Quiz, QuizSettings } from './quizzes-api'

/** The stored quiz as the settings request takes it (the window in the org's wall clock); `title` replaces the stored one. */
export function settingsOf(q: Quiz, tz: string, title: string = q.title): QuizSettings {
  return {
    title,
    category_id: q.category_id,
    opens_at: q.opens_at ? wallClock(q.opens_at, tz) : '',
    closes_at: q.closes_at ? wallClock(q.closes_at, tz) : '',
    time_limit_minutes: q.time_limit_minutes,
    max_attempts: q.max_attempts,
    scoring_policy: q.scoring_policy,
    navigation: q.navigation,
    shuffle_questions: q.shuffle_questions,
    shuffle_choices: q.shuffle_choices,
    score_rounding: q.score_rounding,
  }
}
