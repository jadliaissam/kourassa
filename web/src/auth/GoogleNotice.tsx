import { useI18n } from '../i18n/i18n-context'
import { googleErrorKey } from './google-api'
import type { GoogleReturn } from './google-return'

/** What the redirect back from Google said, if anything. */
export default function GoogleNotice({ testId, back }: { testId: string; back: GoogleReturn }) {
  const { t } = useI18n()
  if (!back.error && !back.result) return null
  const tone = back.error ? 'bg-danger-subtle text-danger-fg' : 'bg-success-subtle text-success-fg'
  return (
    <p data-testid={testId} role={back.error ? 'alert' : 'status'} className={`animate-step-in rounded-lg px-3 py-2 text-sm motion-reduce:animate-none ${tone}`}>
      {t(back.error ? googleErrorKey(back.error) : back.result === 'linked' ? 'google.linked' : 'google.reauthDone')}
    </p>
  )
}
