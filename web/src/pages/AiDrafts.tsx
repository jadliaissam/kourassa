// AI question generation in the bank (M9-T04b; docs/specs/ai.md "Generation
// screens"). Above the bank's list: "Générer des questions" opens a dialog
// (topic, the course's pages, kinds, count, language, provider, an optional
// class for the org's key); the course's recent generations show their state;
// the drafts wait for the professor: accept as is, edit then accept (the
// draft's form page), or discard. Live through `ai.request_done` (app/ai-api),
// no polling. Hidden when AI is off on the server and for an impersonating
// admin.
import { useInfiniteQuery, useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { aiKeysQuery, PROVIDER_NAME, PROVIDERS, type Provider } from '../app/ai-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Checkbox } from '../ui/Checkbox'
import { Icon } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import {
  acceptDraft,
  COUNT_MAX,
  discardDraft,
  DRAFT_ERRORS,
  draftsQuery,
  GEN_KINDS,
  GEN_LANGUAGES,
  generateQuestions,
  GENERATE_ERRORS,
  GENERATION_FAILURES,
  generationsQuery,
  PAGES_MAX,
  TOPIC_MAX,
  type AiDraft,
  type GenKind,
  type GenLanguage,
  type Generation,
} from '../workspace/ai-drafts-api'
import { classesQuery } from '../workspace/classes-api'
import { itemsQuery } from '../workspace/items-api'
import { sectionsQuery, type Section } from '../workspace/sections-api'

const Markdown = lazy(() => import('../markdown/Markdown'))

const LANGUAGE: Record<GenLanguage, MessageKey> = {
  fr: 'classAi.language.fr',
  ar: 'classAi.language.ar',
  en: 'classAi.language.en',
}

/** The bank's AI part; nothing while the keys load, when AI is off, or for an impersonating admin. */
export function AiBankPanel({ orgId, courseId, courseLanguage }: { orgId: string; courseId: string; courseLanguage?: string }) {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const impersonating = Boolean(me?.impersonator_id)
  const keys = useQuery({ ...aiKeysQuery({ kind: 'own' }), enabled: !impersonating })
  const generations = useQuery({ ...generationsQuery(courseId), enabled: keys.isSuccess })
  const drafts = useQuery({ ...draftsQuery(courseId), enabled: keys.isSuccess })
  const [open, setOpen] = useState(false)
  // Loading, AI off (503) or a failing read: the bank alone (the AI part is an extra, never in the way).
  if (impersonating || !keys.isSuccess) return null
  const ownProviders = keys.data.map((k) => k.provider)
  const recent = (generations.data ?? []).slice(0, 5)
  const list = drafts.data ?? []
  return (
    <section data-testid="bank-ai" aria-labelledby="bank-ai-title" className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4">
      <div data-testid="bank-ai-head" className="flex flex-wrap items-start gap-3">
        <div data-testid="bank-ai-heading" className="min-w-0 flex-1 basis-60">
          <h2 id="bank-ai-title" data-testid="bank-ai-title" className="text-base font-semibold">
            {t('aiGen.title')}
          </h2>
          <p data-testid="bank-ai-hint" className="text-sm text-fg-muted">
            {t('aiGen.hint')}
          </p>
        </div>
        <Button testId="bank-ai-generate" variant="secondary" onClick={() => setOpen(true)}>
          <Icon testId="bank-ai-generate-icon" name="sparkles" className="size-4" />
          {t('aiGen.generate')}
        </Button>
      </div>
      {generations.isError && <FormError testId="bank-ai-generations-error" message={t(errorMessageKey(generations.error))} />}
      {recent.length > 0 && (
        <ul data-testid="bank-ai-generations" aria-label={t('aiGen.recent')} className="flex flex-col gap-1.5">
          {recent.map((g) => (
            <GenerationRow key={g.id} g={g} />
          ))}
        </ul>
      )}
      {drafts.isPending ? (
        <SkeletonText testId="bank-ai-drafts-loading" lines={2} />
      ) : drafts.isError ? (
        <FormError testId="bank-ai-drafts-error" message={t(errorMessageKey(drafts.error))} />
      ) : list.length === 0 ? (
        <p data-testid="bank-ai-drafts-empty" className="text-sm text-fg-muted">
          {t('aiGen.noDrafts')}
        </p>
      ) : (
        <ul data-testid="bank-ai-drafts" aria-label={t('aiGen.drafts')} className="flex flex-col gap-3">
          {list.map((d, i) => (
            <DraftCard key={d.id} orgId={orgId} courseId={courseId} draft={d} index={i} />
          ))}
        </ul>
      )}
      {open && <GenerateDialog courseId={courseId} ownProviders={ownProviders} courseLanguage={courseLanguage} onClose={() => setOpen(false)} />}
    </section>
  )
}

function GenerationRow({ g }: { g: Generation }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `bank-ai-generation-${g.id}`
  const state = g.status === 'done' ? 'ok' : g.status === 'failed' ? 'failed' : g.status === 'canceled' ? 'canceled' : 'running'
  return (
    <li data-testid={id} data-state={state} role="status" className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-sm">
      <span data-testid={`${id}-topic`} dir="auto" className="min-w-0 max-w-full truncate font-medium">
        {g.topic}
      </span>
      <span data-testid={`${id}-when`} className="text-xs text-fg-muted">
        {fmt.relative(g.created_at)}
      </span>
      <span
        data-testid={`${id}-state`}
        className={state === 'failed' ? 'text-danger' : state === 'ok' ? 'text-success-fg' : 'text-fg-muted'}
      >
        {state === 'running'
          ? t('aiGen.running')
          : state === 'canceled'
            ? t('aiGen.canceled')
            : state === 'ok'
              ? t('aiGen.done', { drafts: fmt.number(g.drafts), dropped: fmt.number(g.dropped) })
              : t('aiGen.failed', { reason: t(GENERATION_FAILURES[g.error_code ?? ''] ?? 'ai.test.error.generic') })}
      </span>
      {state === 'failed' && g.provider_code && (
        <span data-testid={`${id}-provider-code`} className="text-xs text-fg-muted">
          {t('ai.test.providerCode')} <bdi data-testid={`${id}-provider-code-value`} dir="ltr">{g.provider_code}</bdi>
        </span>
      )}
    </li>
  )
}

function DraftCard({ orgId, courseId, draft, index }: { orgId: string; courseId: string; draft: AiDraft; index: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const accept = useMutation({
    mutationFn: () => acceptDraft(qc, courseId, draft.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('aiGen.accepted') }),
  })
  const discard = useMutation({
    mutationFn: () => discardDraft(qc, courseId, draft.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('aiGen.discarded') }),
  })
  const busy = accept.isPending || discard.isPending
  const failure = accept.error ?? discard.error
  const id = `bank-ai-draft-${draft.id}`
  const n = index + 1
  return (
    <li data-testid={id} className="flex flex-col gap-3 rounded-xl border border-border bg-surface p-4 shadow-xs motion-safe:animate-fade-in">
      <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-1.5">
        <Badge testId={`${id}-kind`} tone="brand">
          {t(`questions.kind.${draft.kind}`)}
        </Badge>
        <span data-testid={`${id}-points`} className="text-xs tabular-nums text-fg-muted">
          {t('questions.pointsValue', { points: fmt.number(draft.points) })}
        </span>
        <span data-testid={`${id}-expires`} className="text-xs text-fg-muted">
          {t('aiGen.expires', { when: fmt.dateTime(draft.expires_at, 'short') })}
        </span>
      </div>
      <Suspense fallback={<SkeletonText testId={`${id}-prompt-loading`} lines={2} />}>
        <Markdown testId={`${id}-prompt`} source={draft.prompt_md} className="text-sm" />
      </Suspense>
      <DraftAnswer id={id} draft={draft} />
      {failure && <FormError testId={`${id}-error`} message={t(errorMessageKey(failure, DRAFT_ERRORS))} />}
      <div data-testid={`${id}-actions`} className="flex flex-wrap justify-end gap-2">
        <Button
          testId={`${id}-discard`}
          variant="ghost"
          size="sm"
          disabled={busy}
          loading={discard.isPending}
          aria-label={t('aiGen.discardOf', { n: fmt.number(n) })}
          onClick={() => {
            accept.reset()
            discard.reset()
            discard.mutate()
          }}
        >
          <Icon testId={`${id}-discard-icon`} name="trash" className="size-4" />
          {t('aiGen.discard')}
        </Button>
        <Link
          data-testid={`${id}-edit`}
          to="/workspace/$orgId/courses/$courseId/ai-drafts/$draftId"
          params={{ orgId, courseId, draftId: draft.id }}
          aria-label={t('aiGen.editOf', { n: fmt.number(n) })}
          className={buttonClasses('secondary', 'sm')}
        >
          <Icon testId={`${id}-edit-icon`} name="pencil" className="size-4" />
          {t('aiGen.edit')}
        </Link>
        <Button
          testId={`${id}-accept`}
          size="sm"
          disabled={busy}
          loading={accept.isPending}
          aria-label={t('aiGen.acceptOf', { n: fmt.number(n) })}
          onClick={() => {
            accept.reset()
            discard.reset()
            accept.mutate()
          }}
        >
          <Icon testId={`${id}-accept-icon`} name="check" className="size-4" />
          {t('aiGen.accept')}
        </Button>
      </div>
    </li>
  )
}

/** The draft's answer, as the bank's form would hold it. */
function DraftAnswer({ id, draft }: { id: string; draft: AiDraft }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (draft.kind === 'single' || draft.kind === 'multiple') {
    return (
      <ul data-testid={`${id}-choices`} className="flex flex-col gap-1 text-sm">
        {draft.choices.map((c, i) => (
          <li key={c.id} data-testid={`${id}-choice-${i}`} data-correct={c.correct ? 'true' : 'false'} className="flex items-start gap-2">
            <span data-testid={`${id}-choice-${i}-mark`} className={c.correct ? 'text-success-fg' : 'text-fg-muted'} aria-hidden="true">
              {c.correct ? <Icon testId={`${id}-choice-${i}-icon`} name="check" className="mt-0.5 size-4" /> : <span data-testid={`${id}-choice-${i}-blank`} className="inline-block size-4" />}
            </span>
            <span data-testid={`${id}-choice-${i}-text`} dir="auto" className={c.correct ? 'font-medium' : ''}>
              {c.text}
              {c.correct && <span data-testid={`${id}-choice-${i}-right`} className="sr-only"> ({t('aiGen.rightAnswer')})</span>}
            </span>
          </li>
        ))}
      </ul>
    )
  }
  const text =
    draft.kind === 'true_false'
      ? t('aiGen.answer', { answer: t(draft.value ? 'questions.true' : 'questions.false') })
      : draft.kind === 'numeric'
        ? t(draft.tolerance ? 'aiGen.answerTolerance' : 'aiGen.answer', {
            answer: draft.number === null ? '—' : fmt.number(draft.number),
            tolerance: fmt.number(draft.tolerance),
          })
        : t('aiGen.acceptedAnswers', { answers: draft.accepted.join(' · ') })
  return (
    <p data-testid={`${id}-answer`} dir="auto" className="text-sm">
      {text}
    </p>
  )
}

/** A course page the dialog offers as material. */
interface PageOption {
  id: string
  title: string
  section: string
}

function GenerateDialog({ courseId, ownProviders, courseLanguage, onClose }: { courseId: string; ownProviders: Provider[]; courseLanguage?: string; onClose: () => void }) {
  const { t, locale } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [topic, setTopic] = useState('')
  const [kinds, setKinds] = useState<GenKind[]>(['single', 'multiple', 'true_false'])
  const [count, setCount] = useState(5)
  const startLanguage = GEN_LANGUAGES.find((l) => l === courseLanguage) ?? GEN_LANGUAGES.find((l) => l === locale) ?? 'fr'
  const [language, setLanguage] = useState<GenLanguage>(startLanguage)
  const [provider, setProvider] = useState<Provider>(ownProviders[0] ?? 'openai')
  const [classId, setClassId] = useState('')
  const [pages, setPages] = useState<string[]>([])
  const [tried, setTried] = useState(false)

  // The course's pages, section by section (a chapter after its section).
  const sections = useQuery(sectionsQuery(courseId))
  const flat: Section[] = (sections.data ?? []).flatMap((s) => [s, ...(s.chapters ?? [])]).filter((s) => s.items > 0)
  const items = useQueries({ queries: flat.map((s) => itemsQuery(courseId, s.id)) })
  const pageOptions: PageOption[] = flat.flatMap((s, i) =>
    (items[i]?.data ?? []).filter((it) => it.kind === 'page').map((it) => ({ id: it.id, title: it.title, section: s.title })),
  )
  const pagesLoading = sections.isPending || items.some((q) => q.isPending)
  const pagesError = sections.error ?? items.find((q) => q.isError)?.error

  // This course's classes in the active org (the org key serves through one).
  const classes = useInfiniteQuery(classesQuery)
  // Every page (a professor's classes are few): the course's class may sit past the first.
  useEffect(() => {
    if (classes.hasNextPage && !classes.isFetchingNextPage && !classes.isError) void classes.fetchNextPage()
  }, [classes])
  const courseClasses = (classes.data?.pages.flatMap((p) => p.classes) ?? []).filter((c) => c.course_id === courseId && c.archived_at === null)

  const start = useMutation({
    mutationFn: () =>
      generateQuestions(qc, courseId, {
        provider,
        topic: topic.trim(),
        item_ids: pages,
        kinds: GEN_KINDS.filter((k) => kinds.includes(k)),
        count,
        language,
        ...(classId ? { class_id: classId } : {}),
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('aiGen.started') })
      onClose()
    },
  })
  const problem: MessageKey | null = !topic.trim() ? 'aiGen.error.topic' : kinds.length === 0 ? 'aiGen.error.kinds' : pages.length > PAGES_MAX ? 'aiGen.error.items' : null
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (problem || start.isPending) return
    start.reset()
    start.mutate()
  }
  const toggleKind = (k: GenKind, on: boolean) => setKinds((ks) => (on ? [...ks, k] : ks.filter((x) => x !== k)))
  const togglePage = (pid: string, on: boolean) => setPages((ps) => (on ? [...ps, pid] : ps.filter((x) => x !== pid)))
  const error = tried && problem ? t(problem) : start.isError ? t(errorMessageKey(start.error, GENERATE_ERRORS)) : null

  return (
    <Modal
      testId="bank-ai-dialog"
      open
      onClose={onClose}
      busy={start.isPending}
      title={t('aiGen.dialogTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="bank-ai-dialog-cancel" variant="ghost" disabled={start.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="bank-ai-dialog-submit" type="submit" form="bank-ai-dialog-form" loading={start.isPending}>
            {t('aiGen.submit')}
          </Button>
        </>
      }
    >
      <form id="bank-ai-dialog-form" data-testid="bank-ai-dialog-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
        <Textarea
          testId="bank-ai-dialog-topic"
          label={t('aiGen.topic')}
          hint={t('aiGen.topicHint')}
          dir="auto"
          rows={3}
          maxLength={TOPIC_MAX}
          value={topic}
          onChange={(e) => setTopic(e.target.value)}
        />
        <fieldset data-testid="bank-ai-dialog-pages" className="flex flex-col gap-2">
          <legend data-testid="bank-ai-dialog-pages-legend" className="mb-1 text-sm font-medium">
            {t('aiGen.pages')}
          </legend>
          <p data-testid="bank-ai-dialog-pages-hint" className="text-sm text-fg-muted">
            {t('aiGen.pagesHint', { max: PAGES_MAX })}
          </p>
          {pagesLoading ? (
            <SkeletonText testId="bank-ai-dialog-pages-loading" lines={2} />
          ) : pagesError ? (
            <FormError testId="bank-ai-dialog-pages-error" message={t(errorMessageKey(pagesError))} />
          ) : pageOptions.length === 0 ? (
            <p data-testid="bank-ai-dialog-pages-empty" className="text-sm text-fg-muted">
              {t('aiGen.noPages')}
            </p>
          ) : (
            <div data-testid="bank-ai-dialog-pages-list" className="flex max-h-48 flex-col gap-1 overflow-y-auto">
              {pageOptions.map((p) => (
                <Checkbox
                  key={p.id}
                  testId={`bank-ai-dialog-page-${p.id}`}
                  label={`${p.section} · ${p.title}`}
                  checked={pages.includes(p.id)}
                  disabled={!pages.includes(p.id) && pages.length >= PAGES_MAX}
                  onChange={(e) => togglePage(p.id, e.target.checked)}
                />
              ))}
            </div>
          )}
        </fieldset>
        <fieldset data-testid="bank-ai-dialog-kinds" className="flex flex-col gap-1">
          <legend data-testid="bank-ai-dialog-kinds-legend" className="mb-1 text-sm font-medium">
            {t('aiGen.kinds')}
          </legend>
          {GEN_KINDS.map((k) => (
            <Checkbox key={k} testId={`bank-ai-dialog-kind-${k}`} label={t(`questions.kind.${k}`)} checked={kinds.includes(k)} onChange={(e) => toggleKind(k, e.target.checked)} />
          ))}
        </fieldset>
        <div data-testid="bank-ai-dialog-row" className="grid gap-4 sm:grid-cols-2">
          <Select
            testId="bank-ai-dialog-count"
            label={t('aiGen.count')}
            value={String(count)}
            options={Array.from({ length: COUNT_MAX }, (_, i) => ({ value: String(i + 1), label: String(i + 1) }))}
            onChange={(e) => setCount(Number(e.target.value))}
          />
          <Select
            testId="bank-ai-dialog-language"
            label={t('aiGen.language')}
            value={language}
            options={GEN_LANGUAGES.map((l) => ({ value: l, label: t(LANGUAGE[l]) }))}
            onChange={(e) => setLanguage(e.target.value as GenLanguage)}
          />
          <Select
            testId="bank-ai-dialog-provider"
            label={t('aiGen.provider')}
            value={provider}
            options={PROVIDERS.map((p) => ({ value: p, label: ownProviders.includes(p) ? t('aiGen.ownKey', { provider: t(PROVIDER_NAME[p]) }) : t(PROVIDER_NAME[p]) }))}
            onChange={(e) => setProvider(e.target.value as Provider)}
          />
          <Select
            testId="bank-ai-dialog-class"
            label={t('aiGen.class')}
            hint={ownProviders.includes(provider) ? t('aiGen.classHintOwn') : t('aiGen.classHint')}
            placeholder={t('aiGen.noClass')}
            value={classId}
            options={courseClasses.map((c) => ({ value: c.id, label: c.title }))}
            onChange={(e) => setClassId(e.target.value)}
          />
        </div>
        {error && <FormError testId="bank-ai-dialog-error" message={error} />}
      </form>
    </Modal>
  )
}
