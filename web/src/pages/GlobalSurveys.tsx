// The professor-level "Sondages" (docs/plans/SURVEYS-GLOBAL.md §4; server:
// docs/specs/surveys.md §10): public research surveys that belong to no class
// and that students do not see.
// - /workspace/$orgId/surveys: the list with state, validity date, responses
//   and link status; a new one is blank or from a template.
// - /workspace/$orgId/surveys/$surveyId: the detail (SurveyDetail, global scope).
import { useQuery } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { InfoBanner } from '../ui/InfoBanner'
import { Skeleton } from '../ui/Skeleton'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { GLOBAL_SCOPE, SURVEY_ERRORS, surveysQuery } from '../workspace/surveys-api'
import { SurveyDetail } from './SurveyDetail'
import { NewSurvey, SurveyListBody } from './SurveyList'
import { useSurveyT } from './survey-scope'

const listRoute = getRouteApi('/workspace/$orgId/surveys/')
const detailRoute = getRouteApi('/workspace/$orgId/surveys/$surveyId')

const PREFIX = 'global-surveys'

export function GlobalSurveysPage() {
  const { orgId } = listRoute.useParams()
  const t = useSurveyT(GLOBAL_SCOPE)
  const navigate = useNavigate()
  const list = useQuery(surveysQuery(GLOBAL_SCOPE))
  const readOnly = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const [creating, setCreating] = useState<string | null>(null)
  const items = list.data?.surveys
  const allowed = list.data?.public_allowed !== false
  const canCreate = !readOnly && allowed
  const open = (surveyId: string) => void navigate({ to: '/workspace/$orgId/surveys/$surveyId', params: { orgId, surveyId } })
  return (
    <ProfessorShell orgId={orgId} active="surveys">
      <section data-testid={PREFIX} aria-label={t('gsurveys.title')} aria-busy={list.isFetching} className="flex flex-col gap-4">
        <div data-testid={`${PREFIX}-heading`} className="flex flex-wrap items-end justify-between gap-3">
          <div data-testid={`${PREFIX}-heading-text`} className="min-w-0">
            <h1 data-testid={`${PREFIX}-title`} className="text-title-root md:text-title-1">
              {t('gsurveys.title')}
            </h1>
            <p data-testid={`${PREFIX}-intro`} className="text-body-sm text-fg-muted md:text-body">
              {t('gsurveys.list.intro')}
            </p>
            {items && items.length > 0 && (
              <p data-testid={`${PREFIX}-summary`} className="text-body-sm text-fg-muted">
                {t('surveys.summary', { count: items.length })}
              </p>
            )}
          </div>
          {canCreate && (
            <Button testId={`${PREFIX}-new`} variant="dark" className="max-md:w-full" size="lg" icon="plus" onClick={() => setCreating('')}>
              {t('surveys.new')}
            </Button>
          )}
        </div>
        {list.data && !allowed && (
          <InfoBanner testId={`${PREFIX}-off`} tone="warning" live="none">
            {t('gsurveys.list.off')}
          </InfoBanner>
        )}
        {readOnly && (
          <p data-testid={`${PREFIX}-read-only`} role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
            {t('surveys.readOnly')}
          </p>
        )}
        {list.isPending ? (
          <div data-testid={`${PREFIX}-loading`} aria-hidden="true" className="flex flex-col gap-3">
            {[0, 1, 2].map((i) => (
              <Skeleton key={i} testId={`${PREFIX}-loading-row-${i}`} className="h-24 rounded-2xl" />
            ))}
          </div>
        ) : list.isError ? (
          <div data-testid={`${PREFIX}-failed`} className="flex flex-wrap items-center gap-3">
            <FormError testId={`${PREFIX}-error`} message={t(errorMessageKey(list.error, SURVEY_ERRORS))} />
            <Button testId={`${PREFIX}-retry`} size="sm" variant="secondary" onClick={() => void list.refetch()}>
              {t('surveys.retry')}
            </Button>
          </div>
        ) : items!.length === 0 ? (
          <EmptyState
            testId={`${PREFIX}-empty`}
            icon="clipboardCheck"
            title={t('surveys.empty')}
            description={t('surveys.emptyHint')}
            action={
              canCreate ? (
                <Button testId={`${PREFIX}-empty-new`} icon="plus" onClick={() => setCreating('')}>
                  {t('surveys.new')}
                </Button>
              ) : undefined
            }
          />
        ) : (
          <SurveyListBody scope={GLOBAL_SCOPE} prefix={PREFIX} items={items!} canCreate={canCreate} onOpen={open} onCreate={(key) => setCreating(key)} />
        )}
        {canCreate && creating !== null && (
          <NewSurvey
            scope={GLOBAL_SCOPE}
            prefix={PREFIX}
            initialTemplate={creating}
            onClose={() => setCreating(null)}
            onSaved={(s) => {
              setCreating(null)
              open(s.id)
            }}
          />
        )}
      </section>
    </ProfessorShell>
  )
}

export function GlobalSurveyPage() {
  const { orgId, surveyId } = detailRoute.useParams()
  const navigate = useNavigate()
  const readOnly = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  return (
    <ProfessorShell orgId={orgId} active="surveys">
      <SurveyDetail scope={GLOBAL_SCOPE} surveyId={surveyId} readOnly={readOnly} onBack={() => void navigate({ to: '/workspace/$orgId/surveys', params: { orgId } })} />
    </ProfessorShell>
  )
}
