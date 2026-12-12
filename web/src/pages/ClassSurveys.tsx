// The class's "Sondages" tab, the professor's side (SV-T03;
// docs/specs/surveys.md): the class's surveys with their state, access and
// response counts; a new one is made blank or from a template in a dialog and
// opens in its detail (SurveyDetail), where the settings, the access mode and
// the form builder live. Read only on an archived class and under impersonation.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Skeleton } from '../ui/Skeleton'
import { SURVEY_ERRORS, classScope, surveysQuery } from '../workspace/surveys-api'
import { SurveyDetail } from './SurveyDetail'
import { NewSurvey, SurveyListBody } from './SurveyList'

export function SurveysTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const scope = classScope(classId)
  const list = useQuery(surveysQuery(scope))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const [openId, setOpenId] = useState<string | null>(null)
  const [creating, setCreating] = useState<string | null>(null)
  const items = list.data?.surveys
  return (
    <section data-testid="surveys" aria-label={t('class.tab.surveys')} aria-busy={list.isFetching} className="flex flex-col gap-4">
      {openId ? (
        <SurveyDetail scope={scope} surveyId={openId} readOnly={readOnly} onBack={() => setOpenId(null)} />
      ) : (
        <>
          <div data-testid="surveys-heading" className="flex flex-wrap items-end justify-between gap-3">
            <div data-testid="surveys-heading-text" className="min-w-0">
              <h2 data-testid="surveys-title" className="text-title-root md:text-title-1">
                {t('surveys.title')}
              </h2>
              <p data-testid="surveys-intro" className="text-body-sm text-fg-muted md:text-body">
                {t('surveys.list.intro')}
              </p>
              {items && items.length > 0 && (
                <p data-testid="surveys-summary" className="text-body-sm text-fg-muted">
                  {t('surveys.summary', { count: items.length })}
                </p>
              )}
            </div>
            {!readOnly && (
              <Button testId="surveys-new" variant="dark" className="max-md:w-full" size="lg" icon="plus" onClick={() => setCreating('')}>
                {t('surveys.new')}
              </Button>
            )}
          </div>
          {readOnly && (
            <p data-testid="surveys-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
              {t('surveys.readOnly')}
            </p>
          )}
          {list.isPending ? (
            <div data-testid="surveys-loading" aria-hidden="true" className="flex flex-col gap-3">
              {[0, 1, 2].map((i) => (
                <Skeleton key={i} testId={`surveys-loading-row-${i}`} className="h-24 rounded-2xl" />
              ))}
            </div>
          ) : list.isError ? (
            <div data-testid="surveys-failed" className="flex flex-wrap items-center gap-3">
              <FormError testId="surveys-error" message={t(errorMessageKey(list.error, SURVEY_ERRORS))} />
              <Button testId="surveys-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
                {t('surveys.retry')}
              </Button>
            </div>
          ) : items!.length === 0 ? (
            <EmptyState
              testId="surveys-empty"
              icon="clipboardCheck"
              title={t('surveys.empty')}
              description={readOnly ? undefined : t('surveys.emptyHint')}
              action={
                readOnly ? undefined : (
                  <Button testId="surveys-empty-new" icon="plus" onClick={() => setCreating('')}>
                    {t('surveys.new')}
                  </Button>
                )
              }
            />
          ) : (
            <SurveyListBody scope={scope} prefix="surveys" items={items!} canCreate={!readOnly} onOpen={setOpenId} onCreate={(key) => setCreating(key)} />
          )}
        </>
      )}
      {!readOnly && creating !== null && (
        <NewSurvey
          scope={scope}
          prefix="surveys"
          initialTemplate={creating}
          onClose={() => setCreating(null)}
          onSaved={(s) => {
            setCreating(null)
            setOpenId(s.id)
          }}
        />
      )}
    </section>
  )
}

