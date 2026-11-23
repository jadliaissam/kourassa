// The "Générer des questions" dialog of a course's bank (UX7-T07; mockups
// QuestionGenerate and MQuestionGenerate, docs/specs/ai.md "AI generation
// options"). Step 1, what the questions are about: the course's pages, a topic
// or a pasted text (the topic doubles as the optional instruction), up to
// three bank questions as style examples. Step 2, which questions: a count per
// kind (eight kinds, ten in all), the level, the language, the tags, and two
// switches (cite the source, avoid duplicates). The provider and the class for
// the organisation's key stay at the end. A desktop dialog, a bottom sheet on
// phones. There is no "explain" switch: the bank has no explanation field.
import { useInfiniteQuery, useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { useFormat } from '../i18n/time-zone'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { PROVIDER_NAME, PROVIDERS, type Provider } from '../app/ai-api'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Badge } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Stepper } from '../ui/Stepper'
import { Switch } from '../ui/Switch'
import { Textarea } from '../ui/Textarea'
import { useIsPhone } from '../ui/useIsPhone'
import { useToast } from '../ui/toast-context'
import {
  COUNT_MAX,
  EXAMPLES_MAX,
  GEN_KINDS,
  GEN_LANGUAGES,
  GEN_LEVELS,
  GEN_TAGS_MAX,
  generateQuestions,
  GENERATE_ERRORS,
  PAGES_MAX,
  TEXT_MAX,
  TOPIC_MAX,
  withoutAiTag,
  type GenCounts,
  type GenKind,
  type GenLanguage,
  type GenLevel,
} from '../workspace/ai-drafts-api'
import { classesQuery } from '../workspace/classes-api'
import { itemsQuery } from '../workspace/items-api'
import { bankQuery, parseTags, TAG_MAX } from '../workspace/questions-api'
import { sectionsQuery, type Section } from '../workspace/sections-api'

const LANGUAGE: Record<GenLanguage, MessageKey> = {
  fr: 'classAi.language.fr',
  ar: 'classAi.language.ar',
  en: 'classAi.language.en',
}

const LEVEL: Record<GenLevel, MessageKey> = {
  discovery: 'aiGen.level.discovery',
  intermediate: 'aiGen.level.intermediate',
  advanced: 'aiGen.level.advanced',
  mixed: 'aiGen.level.mixed',
}

type Source = 'pages' | 'topic' | 'text'
const SOURCES: Source[] = ['pages', 'topic', 'text']

/** What the bank starts with: five questions over the three common kinds. */
const START_COUNTS: GenCounts = { single: 3, multiple: 1, true_false: 1 }

/** A course page the dialog offers as material. */
interface PageOption {
  id: string
  title: string
  section: string
}

/** A numbered heading of the dialog (1 Sur quoi ?, 2 Quelles questions ?). */
function Step({ id, n, title, children }: { id: string; n: number; title: string; children: ReactNode }) {
  return (
    <section data-testid={`bank-ai-dialog-${id}`} aria-labelledby={`bank-ai-dialog-${id}-title`} className="flex flex-col gap-3">
      <h3 data-testid={`bank-ai-dialog-${id}-title`} id={`bank-ai-dialog-${id}-title`} className="flex items-center gap-2 font-display text-body font-semibold">
        <span data-testid={`bank-ai-dialog-${id}-number`} aria-hidden="true" className="inline-flex size-6 items-center justify-center rounded-pill bg-inverse text-caption font-bold text-inverse-fg">
          {n}
        </span>
        {title}
      </h3>
      {children}
    </section>
  )
}

export function AiGenerateDialog({ courseId, ownProviders, courseLanguage, onClose }: { courseId: string; ownProviders: Provider[]; courseLanguage?: string; onClose: () => void }) {
  const { t, locale } = useI18n()
  const phone = useIsPhone()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [source, setSource] = useState<Source>('pages')
  const [topic, setTopic] = useState('')
  const [text, setText] = useState('')
  const [pages, setPages] = useState<string[]>([])
  const [examples, setExamples] = useState<string[]>([])
  const [showExamples, setShowExamples] = useState(false)
  const [counts, setCounts] = useState<GenCounts>(START_COUNTS)
  const [level, setLevel] = useState<GenLevel>('mixed')
  const startLanguage = GEN_LANGUAGES.find((l) => l === courseLanguage) ?? GEN_LANGUAGES.find((l) => l === locale) ?? 'fr'
  const [language, setLanguage] = useState<GenLanguage>(startLanguage)
  const [tags, setTags] = useState('')
  const [cite, setCite] = useState(false)
  const [avoid, setAvoid] = useState(false)
  const [provider, setProvider] = useState<Provider>(ownProviders[0] ?? 'openai')
  const [classId, setClassId] = useState('')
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

  // The bank's active questions, read only when the examples list is opened (the first page is enough to pick from).
  const bank = useInfiniteQuery({ ...bankQuery(courseId, {}), enabled: showExamples })
  const bankRows = bank.data?.pages.flatMap((p) => p.questions) ?? []

  // This course's classes in the active org (the org key serves through one).
  const classes = useInfiniteQuery(classesQuery)
  // Every page (a professor's classes are few): the course's class may sit past the first.
  useEffect(() => {
    if (classes.hasNextPage && !classes.isFetchingNextPage && !classes.isError) void classes.fetchNextPage()
  }, [classes])
  const courseClasses = (classes.data?.pages.flatMap((p) => p.classes) ?? []).filter((c) => c.course_id === courseId && c.archived_at === null)

  const total = GEN_KINDS.reduce((n, k) => n + (counts[k] ?? 0), 0)
  const tagList = withoutAiTag(parseTags(tags))

  const start = useMutation({
    mutationFn: () => {
      const kept: GenCounts = {}
      for (const k of GEN_KINDS) if ((counts[k] ?? 0) > 0) kept[k] = counts[k]
      const words = topic.trim()
      return generateQuestions(qc, courseId, {
        provider,
        ...(words ? { topic: words } : {}),
        ...(source === 'text' ? { text: text.trim() } : {}),
        ...(source === 'pages' ? { item_ids: pages } : {}),
        ...(examples.length > 0 ? { example_ids: examples } : {}),
        counts: kept,
        level,
        language,
        ...(tagList.length > 0 ? { tags: tagList } : {}),
        cite_source: cite,
        avoid_duplicates: avoid,
        ...(classId ? { class_id: classId } : {}),
      })
    },
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('aiGen.started') })
      onClose()
    },
  })

  const problem: MessageKey | null =
    source === 'topic' && !topic.trim()
      ? 'aiGen.error.topic'
      : source === 'text' && !text.trim()
        ? 'aiGen.error.source'
        : source === 'text' && text.length > TEXT_MAX
          ? 'aiGen.error.textTooLong'
          : source === 'pages' && pages.length === 0 && !topic.trim()
            ? 'aiGen.error.source'
            : pages.length > PAGES_MAX && source === 'pages'
              ? 'aiGen.error.items'
              : total < 1
                ? 'aiGen.error.kinds'
                : total > COUNT_MAX
                  ? 'aiGen.error.count'
                  : tagList.length > GEN_TAGS_MAX || tagList.some((x) => x.length > TAG_MAX)
                    ? 'aiGen.error.genTags'
                    : null
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (problem || start.isPending) return
    start.reset()
    start.mutate()
  }
  const setCount = (k: GenKind, n: number) => setCounts((c) => ({ ...c, [k]: n }))
  const togglePage = (pid: string, on: boolean) => setPages((ps) => (on ? [...ps, pid] : ps.filter((x) => x !== pid)))
  const toggleExample = (qid: string, on: boolean) => setExamples((xs) => (on ? [...xs, qid] : xs.filter((x) => x !== qid)))
  const error = tried && problem ? t(problem) : start.isError ? t(errorMessageKey(start.error, GENERATE_ERRORS)) : null
  const submitLabel = total === 1 ? t('aiGen.submitOne') : t('aiGen.submitMany', { n: fmt.number(total) })

  const footer = (
    <>
      <Button testId="bank-ai-dialog-cancel" variant="ghost" size={phone ? 'lg' : 'md'} disabled={start.isPending} onClick={onClose} className={phone ? 'flex-1' : undefined}>
        {t('common.cancel')}
      </Button>
      <Button testId="bank-ai-dialog-submit" type="submit" form="bank-ai-dialog-form" size={phone ? 'lg' : 'md'} loading={start.isPending} disabled={total < 1} className={phone ? 'flex-[2]' : undefined}>
        {submitLabel}
      </Button>
    </>
  )

  const form = (
    <form id="bank-ai-dialog-form" data-testid="bank-ai-dialog-form" noValidate onSubmit={submit} className="flex flex-col gap-6">
      <Step id="step-source" n={1} title={t('aiGen.step1')}>
        <SegmentedControl
          testId="bank-ai-dialog-source"
          label={t('aiGen.source')}
          fill={phone}
          value={source}
          onChange={(v) => setSource(v as Source)}
          options={SOURCES.map((s) => ({ value: s, label: t(`aiGen.source.${s}`) }))}
        />
        {source === 'pages' && (
          <div data-testid="bank-ai-dialog-pages" className="flex flex-col gap-2">
            <p data-testid="bank-ai-dialog-pages-hint" className="text-body-sm text-fg-muted">
              {t('aiGen.pagesHint', { max: PAGES_MAX })}
            </p>
            {pagesLoading ? (
              <SkeletonText testId="bank-ai-dialog-pages-loading" lines={2} />
            ) : pagesError ? (
              <FormError testId="bank-ai-dialog-pages-error" message={t(errorMessageKey(pagesError))} />
            ) : pageOptions.length === 0 ? (
              <p data-testid="bank-ai-dialog-pages-empty" className="text-body-sm text-fg-muted">
                {t('aiGen.noPages')}
              </p>
            ) : (
              <>
                <div data-testid="bank-ai-dialog-pages-list" className="flex max-h-52 flex-col gap-1 overflow-y-auto rounded-control border border-border bg-surface p-3">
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
                <p data-testid="bank-ai-dialog-pages-count" aria-live="polite" className="text-caption text-fg-muted">
                  {t('aiGen.pagesChosen', { n: fmt.number(pages.length), max: fmt.number(PAGES_MAX) })}
                </p>
              </>
            )}
          </div>
        )}
        {source === 'text' && (
          <Textarea
            testId="bank-ai-dialog-text"
            label={t('aiGen.text')}
            hint={t('aiGen.textHint', { max: fmt.number(TEXT_MAX) })}
            dir="auto"
            rows={phone ? 5 : 6}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        )}
        <Textarea
          testId="bank-ai-dialog-topic"
          label={source === 'topic' ? t('aiGen.topic') : t('aiGen.instruction')}
          hint={source === 'topic' ? t('aiGen.topicHint') : t('aiGen.instructionHint')}
          dir="auto"
          rows={source === 'topic' ? 3 : 2}
          maxLength={TOPIC_MAX}
          value={topic}
          onChange={(e) => setTopic(e.target.value)}
        />
        <div data-testid="bank-ai-dialog-examples" className="flex flex-col gap-2">
          <div data-testid="bank-ai-dialog-examples-head" className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span data-testid="bank-ai-dialog-examples-label" className="text-body-sm font-medium">
              {t('aiGen.examples')}
            </span>
            <span data-testid="bank-ai-dialog-examples-count" aria-live="polite" className="text-caption text-fg-muted">
              {t('aiGen.examplesChosen', { n: examples.length, max: EXAMPLES_MAX })}
            </span>
          </div>
          <p data-testid="bank-ai-dialog-examples-hint" className="text-caption text-fg-muted">
            {t('aiGen.examplesHint')}
          </p>
          <div data-testid="bank-ai-dialog-examples-actions">
            <Button testId="bank-ai-dialog-examples-toggle" variant="secondary" size="sm" aria-expanded={showExamples} onClick={() => setShowExamples((v) => !v)}>
              {showExamples ? t('aiGen.examplesClose') : t('aiGen.examplesOpen')}
            </Button>
          </div>
          {showExamples &&
            (bank.isPending ? (
              <SkeletonText testId="bank-ai-dialog-examples-loading" lines={2} />
            ) : bank.isError ? (
              <FormError testId="bank-ai-dialog-examples-error" message={t(errorMessageKey(bank.error))} />
            ) : bankRows.length === 0 ? (
              <p data-testid="bank-ai-dialog-examples-empty" className="text-body-sm text-fg-muted">
                {t('aiGen.examplesEmpty')}
              </p>
            ) : (
              <div data-testid="bank-ai-dialog-examples-list" className="flex max-h-52 flex-col gap-1 overflow-y-auto rounded-control border border-border bg-surface p-3">
                {bankRows.map((q) => (
                  <div key={q.id} data-testid={`bank-ai-dialog-example-${q.id}-row`} className="flex items-start gap-2">
                    <Checkbox
                      testId={`bank-ai-dialog-example-${q.id}`}
                      label={q.excerpt}
                      checked={examples.includes(q.id)}
                      disabled={!examples.includes(q.id) && examples.length >= EXAMPLES_MAX}
                      onChange={(e) => toggleExample(q.id, e.target.checked)}
                    />
                    <Badge testId={`bank-ai-dialog-example-${q.id}-kind`} tone="neutral">
                      {t(`questions.kind.${q.kind}`)}
                    </Badge>
                  </div>
                ))}
              </div>
            ))}
        </div>
      </Step>

      <Step id="step-kinds" n={2} title={t('aiGen.step2')}>
        <fieldset data-testid="bank-ai-dialog-kinds" className="flex flex-col gap-2">
          <legend data-testid="bank-ai-dialog-kinds-legend" className="sr-only">
            {t('aiGen.counts')}
          </legend>
          <div data-testid="bank-ai-dialog-kinds-grid" className="grid gap-2 sm:grid-cols-2">
            {GEN_KINDS.map((k) => {
              const n = counts[k] ?? 0
              const name = t(`questions.kind.${k}`)
              return (
                <div
                  key={k}
                  data-testid={`bank-ai-dialog-kind-${k}`}
                  data-count={n}
                  className={cn('flex items-center justify-between gap-2 rounded-control border bg-surface px-3 py-2', n > 0 ? 'border-accent' : 'border-border')}
                >
                  <span data-testid={`bank-ai-dialog-kind-${k}-name`} className="min-w-0 text-body-sm font-medium">
                    {name}
                  </span>
                  <Stepper
                    testId={`bank-ai-dialog-count-${k}`}
                    label={name}
                    size={phone ? 'lg' : 'sm'}
                    display
                    value={n}
                    min={0}
                    max={Math.max(n, n + COUNT_MAX - total)}
                    onChange={(v) => setCount(k, v)}
                    decrementLabel={t('aiGen.countLess', { kind: name })}
                    incrementLabel={t('aiGen.countMore', { kind: name })}
                  />
                </div>
              )
            })}
          </div>
          <p data-testid="bank-ai-dialog-total" aria-live="polite" className={cn('text-body-sm font-medium', total > COUNT_MAX ? 'text-danger' : 'text-fg-muted')}>
            {t('aiGen.total', { total: fmt.number(total), max: fmt.number(COUNT_MAX) })}
          </p>
        </fieldset>
        <div data-testid="bank-ai-dialog-options" className="grid gap-4 sm:grid-cols-2">
          <Select
            testId="bank-ai-dialog-level"
            label={t('aiGen.level')}
            value={level}
            options={GEN_LEVELS.map((l) => ({ value: l, label: t(LEVEL[l]) }))}
            onChange={(e) => setLevel(e.target.value as GenLevel)}
          />
          <Select
            testId="bank-ai-dialog-language"
            label={t('aiGen.language')}
            value={language}
            options={GEN_LANGUAGES.map((l) => ({ value: l, label: t(LANGUAGE[l]) }))}
            onChange={(e) => setLanguage(e.target.value as GenLanguage)}
          />
        </div>
        <Input
          testId="bank-ai-dialog-tags"
          label={t('aiGen.tags')}
          hint={t('aiGen.tagsGenHint')}
          dir="auto"
          value={tags}
          onChange={(e) => setTags(e.target.value)}
        />
        <div data-testid="bank-ai-dialog-switches" className="flex flex-col">
          <Switch testId="bank-ai-dialog-cite" label={t('aiGen.cite')} hint={t('aiGen.citeHint')} checked={cite} onChange={(e) => setCite(e.target.checked)} />
          <Switch testId="bank-ai-dialog-avoid" label={t('aiGen.avoid')} hint={t('aiGen.avoidHint')} divider checked={avoid} onChange={(e) => setAvoid(e.target.checked)} />
        </div>
        <div data-testid="bank-ai-dialog-key" className="grid gap-4 sm:grid-cols-2">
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
      </Step>
      {error && <FormError testId="bank-ai-dialog-error" message={error} />}
    </form>
  )

  if (phone) {
    return (
      <BottomSheet testId="bank-ai-dialog" open onClose={onClose} busy={start.isPending} title={t('aiGen.dialogTitle')} closeLabel={t('common.close')} description={t('aiGen.dialogDesc')} footer={<div data-testid="bank-ai-dialog-footer-actions" className="flex w-full gap-2">{footer}</div>}>
        {form}
      </BottomSheet>
    )
  }
  return (
    <Modal testId="bank-ai-dialog" open size="2xl" onClose={onClose} busy={start.isPending} title={t('aiGen.dialogTitle')} closeLabel={t('common.close')} description={t('aiGen.dialogDesc')} footer={footer}>
      {form}
    </Modal>
  )
}
