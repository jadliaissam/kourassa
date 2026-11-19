// The admin's AI section on an org's page (M9-T01b; spec docs/specs/ai.md
// "Keys"): the org's keys, then the per-class switch that lets the org's key
// serve a class (off by default, M9 decision 3). A professor's own key needs
// no switch. AI off on the server: a note, and no class list.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId } from 'react'
import { FormError } from './period-ui'
import { aiClassesKey, aiClassesQuery, aiKeysQuery, setAiClassOrgKey, type AiClass } from '../app/ai-api'
import { AiKeys } from '../app/AiKeys'
import { OrgAiUsage } from './OrgAiUsage'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'

export function OrgAi({ orgId }: { orgId: string }) {
  const keys = useQuery(aiKeysQuery({ kind: 'org', orgId }))
  return (
    <>
      <AiKeys scope={{ kind: 'org', orgId }} testId="org-ai-keys" title="ai.keys.orgTitle" hint="ai.keys.orgHint" whenOff="note" />
      {keys.isSuccess && <OrgAiClasses orgId={orgId} />}
      {keys.isSuccess && <OrgAiUsage orgId={orgId} />}
    </>
  )
}

function OrgAiClasses({ orgId }: { orgId: string }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const list = useInfiniteQuery(aiClassesQuery(orgId))
  const toggle = useMutation({
    mutationFn: (c: AiClass) => setAiClassOrgKey(orgId, c.id, !c.org_key_enabled),
    onSuccess: (r, c) => {
      qc.setQueryData(aiClassesKey(orgId), (old: typeof list.data) =>
        old && { ...old, pages: old.pages.map((p) => ({ ...p, classes: p.classes.map((x) => (x.id === r.id ? { ...x, org_key_enabled: r.org_key_enabled } : x)) })) },
      )
      toast.push({ kind: 'success', message: t(r.org_key_enabled ? 'ai.classes.turnedOn' : 'ai.classes.turnedOff', { title: c.title }) })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })
  const classes = list.data?.pages.flatMap((p) => p.classes) ?? []

  return (
    <section data-testid="org-ai-classes" className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="org-ai-classes-title" className="text-base font-semibold">
        {t('ai.classes.title')}
      </h2>
      <p data-testid="org-ai-classes-hint" className="mb-4 text-sm text-fg-muted">
        {t('ai.classes.hint')}
      </p>
      {list.isPending ? (
        <SkeletonText testId="org-ai-classes-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="org-ai-classes-error" message={t(errorMessageKey(list.error))} />
      ) : classes.length === 0 ? (
        <p data-testid="org-ai-classes-empty" className="text-sm text-fg-muted">
          {t('ai.classes.empty')}
        </p>
      ) : (
        <ul data-testid="org-ai-classes-list" className="divide-y divide-border">
          {classes.map((c) => (
            <ClassRow key={c.id} c={c} pending={toggle.isPending && toggle.variables.id === c.id} onToggle={() => toggle.mutate(c)} />
          ))}
        </ul>
      )}
      {list.hasNextPage && (
        <Button testId="org-ai-classes-more" variant="ghost" className="mt-3" loading={list.isFetchingNextPage} onClick={() => list.fetchNextPage()}>
          {t('ai.classes.more')}
        </Button>
      )}
    </section>
  )
}

function ClassRow({ c, pending, onToggle }: { c: AiClass; pending: boolean; onToggle: () => void }) {
  const { t } = useI18n()
  const titleId = useId()
  const id = `org-ai-class-${c.id}`
  return (
    <li data-testid={id} className="flex flex-wrap items-center justify-between gap-3 py-3">
      <div data-testid={`${id}-text`} className="min-w-0">
        <p data-testid={`${id}-title`} id={titleId} className="flex flex-wrap items-center gap-2 font-medium">
          <bdi data-testid={`${id}-name`}>{c.title}</bdi>
          {c.archived && <Badge testId={`${id}-archived`}>{t('ai.classes.archived')}</Badge>}
        </p>
        <p data-testid={`${id}-owner`} className="text-sm text-fg-muted">
          <bdi data-testid={`${id}-owner-name`}>{c.owner_name}</bdi>
        </p>
      </div>
      <Checkbox
        testId={`${id}-toggle`}
        label={t('ai.classes.toggle')}
        aria-label={t('ai.classes.toggleFor', { title: c.title })}
        aria-describedby={titleId}
        checked={c.org_key_enabled}
        disabled={pending}
        onChange={onToggle}
      />
    </li>
  )
}
