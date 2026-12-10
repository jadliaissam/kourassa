// The public survey page, /s/{token} (SV-T04; docs/specs/surveys.md §2
// Public): no shell, no account, never indexed; it says answers are
// anonymous before the first question. The server's guards are honoured: the
// form token goes back with the answers, the proof-of-work is solved when the
// link asks for it, the least fill time is waited, and the hidden "website"
// field stays empty (a bot fills it).
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessage } from '../api/messages'
import { Preferences } from '../app/Preferences'
import { PUBLIC_SURVEY_ERRORS, publicSurveyQuery, submitPublic } from '../auth/public-survey-api'
import { useI18n } from '../i18n/i18n-context'
import { Card } from '../ui/Card'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { SurveyRunner } from './SurveyRunner'
import { defaults, solvePow, type Answers } from './survey-answers'
import { toDraft } from './survey-form'

/** The page is never indexed (the server says so too, in its headers). */
function useNoIndex() {
  useEffect(() => {
    const meta = document.createElement('meta')
    meta.name = 'robots'
    meta.content = 'noindex, nofollow'
    const ref = document.createElement('meta')
    ref.name = 'referrer'
    ref.content = 'no-referrer'
    document.head.append(meta, ref)
    return () => {
      meta.remove()
      ref.remove()
    }
  }, [])
}

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))

export function PublicSurveyPage() {
  const { token } = useParams({ strict: false }) as { token: string }
  const { t } = useI18n()
  useNoIndex()
  const q = useQuery(publicSurveyQuery(token))
  const s = q.data
  // The form's clock: the least fill time counts from here, and from each fresh form token.
  const since = useRef(0)
  const [thanks, setThanks] = useState<string | null>(null)
  const [already, setAlready] = useState(false)
  const [website, setWebsite] = useState('')
  const [solving, setSolving] = useState(false)
  const formToken = s?.form_token
  useEffect(() => {
    since.current = Date.now()
  }, [formToken])

  const send = async (answers: Answers) => {
    if (!s) return
    const left = s.min_fill_seconds * 1000 - (Date.now() - since.current)
    if (left > 0) await wait(left + 200)
    let pow = ''
    if (s.pow_bits > 0) {
      setSolving(true)
      try {
        pow = await solvePow(s.form_token, s.pow_bits)
      } finally {
        setSolving(false)
      }
    }
    try {
      const done = await submitPublic(token, { answers, form_token: s.form_token, pow, website })
      setThanks(done.thanks_message || s.thanks_message)
    } catch (err) {
      if (isApiError(err) && err.code === 'already_answered') return setAlready(true)
      // A used or stale form token: a fresh form (the answers stay), then the visitor sends again.
      if (isApiError(err) && ['invalid_form_token', 'form_token_used', 'too_fast', 'invalid_proof'].includes(err.code)) await q.refetch()
      throw err
    }
  }

  const gone = q.isError && isApiError(q.error) && q.error.status === 404

  return (
    <div data-testid="public-survey" className="flex min-h-dvh flex-col items-center gap-6 bg-canvas p-4 text-fg sm:p-8">
      <span data-testid="public-survey-brand" className="text-2xl font-semibold tracking-tight text-accent rtl:tracking-normal">
        {t('app.name')}
      </span>
      <main data-testid="public-survey-card" className="flex w-full max-w-2xl flex-col gap-5 rounded-2xl border border-border bg-surface p-4 sm:p-8">
        {q.isPending ? (
          <SkeletonText testId="public-survey-loading" lines={5} />
        ) : gone || !s ? (
          <div data-testid="public-survey-gone" className="flex flex-col items-center gap-2 py-8 text-center">
            <Icon testId="public-survey-gone-icon" name="clipboardCheck" className="size-8 text-fg-muted" />
            <h1 data-testid="public-survey-gone-title" className="text-title-2">
              {t('surveys.public.goneTitle')}
            </h1>
            <p data-testid="public-survey-gone-text" className="text-body text-fg-secondary">
              {q.isError && !gone ? errorMessage(t, q.error, PUBLIC_SURVEY_ERRORS) : t('surveys.public.gone')}
            </p>
          </div>
        ) : thanks !== null ? (
          <Card testId="public-survey-thanks" className="flex flex-col items-center gap-2 text-center">
            <Icon testId="public-survey-thanks-icon" name="check" className="size-8 text-success-fg" />
            <h1 data-testid="public-survey-thanks-title" className="text-title-2">
              {t('surveys.form.thanks')}
            </h1>
            <p data-testid="public-survey-thanks-message" dir="auto" className="whitespace-pre-line break-words text-body text-fg-secondary">
              {thanks || t('surveys.form.thanksDefault')}
            </p>
          </Card>
        ) : already ? (
          <FormError testId="public-survey-already" message={t('surveys.public.already')} />
        ) : (
          <>
          <p data-testid="public-survey-password-note" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
            {t('surveys.public.neverPassword')}
          </p>
          <SurveyRunner
            testId="public-survey-form"
            form={s.form}
            title={s.title}
            description={s.description}
            notice={t('surveys.preview.anonymousPublic')}
            initial={defaults(toDraft(s.form))}
            errorKeys={PUBLIC_SURVEY_ERRORS}
            submitLabel={solving ? t('surveys.public.checking') : t('surveys.form.submit')}
            disabled={solving}
            onSubmit={send}
          >
            {/* The honeypot: a person never sees nor fills it. */}
            <div data-testid="public-survey-trap" aria-hidden="true" className="absolute -start-[9999px] h-0 w-0 overflow-hidden">
              <label data-testid="public-survey-website-label" htmlFor="public-survey-website">Website</label>
              <input id="public-survey-website" data-testid="public-survey-website" name="website" tabIndex={-1} autoComplete="off" value={website} onChange={(e) => setWebsite(e.target.value)} />
            </div>
          </SurveyRunner>
          </>
        )}
      </main>
      <Preferences testId="public-survey-prefs" />
    </div>
  )
}
