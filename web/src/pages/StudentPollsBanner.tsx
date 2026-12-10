// The student class page's banner (SG-T05): the open polls not answered yet,
// their count, the soonest closing date and the button to the Polls tab.
import { pendingPolls, soonestClosing, type StudentSurvey } from '../auth/student-surveys-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { InfoBanner } from '../ui/InfoBanner'

export function StudentPollsBanner({ surveys, onOpen }: { surveys: StudentSurvey[] | undefined; onOpen: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const pending = pendingPolls(surveys)
  if (pending.length === 0) return null
  const closing = soonestClosing(pending)
  return (
    <InfoBanner
      testId="student-polls-banner"
      tone="info"
      className="mb-4"
      actions={
        <Button testId="student-polls-banner-open" size="sm" onClick={onOpen}>
          {t('studentPolls.banner.open')}
        </Button>
      }
    >
      <span data-testid="student-polls-banner-count">{t('studentPolls.banner.count', { count: pending.length })}</span>
      {closing && (
        <span data-testid="student-polls-banner-closing" className="tabular-nums">
          {t('studentPolls.banner.closing', { date: fmt.dateTime(closing, 'short') })}
        </span>
      )}
    </InfoBanner>
  )
}
