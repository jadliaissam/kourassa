// A question's form (M3-T01): a new question of the bank, or one of its
// questions. One form: the prompt in Markdown (preview, images), the type's
// answer part (choices with the right ones, or true/false), points and tags.
// The type is chosen on a new question and does not change afterwards. An
// essay or a code question takes a rubric (M5-T03b), beside the form. An AI
// draft (M9-T04b) opens the same form: its kind fixed, saved by an accept.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Textarea } from '../ui/Textarea'
import { SkeletonText } from '../ui/Skeleton'
import { StickyActionBar } from '../ui/StickyActionBar'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { ITEM_ERRORS, uploadCourseFile } from '../workspace/items-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import {
  ACCEPTED_MAX,
  ANSWER_TEXT_MAX,
  CHOICE_TEXT_MAX,
  CHOICES_MAX,
  CHOICES_MIN,
  CODE_LANGUAGES,
  createQuestion,
  GUIDANCE_MAX,
  isManualKind,
  extrasOf,
  itemsProblem,
  matchingProblem,
  MAX_WORDS,
  NUMBER_MAX,
  numberOf,
  parseTags,
  partText,
  POINTS_MAX,
  PROMPT_MAX,
  QUESTION_ERRORS,
  questionKey,
  questionQuery,
  TAG_MAX,
  TAGS_MAX,
  updateQuestion,
  wordBagOf,
  type ItemDraft,
  type PairDraft,
  type Question,
  type QuestionInput,
  type QuestionKind,
} from '../workspace/questions-api'
import { parseCloze } from '../workspace/cloze'
import { useCourseAccess } from '../workspace/course-access'
import { setQuestionRubric } from '../workspace/rubrics-api'
import { acceptDraft, DRAFT_ERRORS, draftsQuery, questionOfDraft, withoutAiTag, type AiDraft } from '../workspace/ai-drafts-api'
import { ClozeFields } from './ClozeFields'
import { clozeProblemText } from './cloze-problem'
import { MatchingFields, OrderingFields } from './MatchingOrderingFields'
import { QuestionKindPicker } from './QuestionKindPicker'
import { QuestionPreview, type PreviewDevice } from './QuestionPreview'
import { RubricAttach } from './RubricAttach'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const WordBagAnswer = lazy(() => import('../quiz/WordBagAnswer'))
const newRoute = getRouteApi('/workspace/$orgId/courses/$courseId/questions/new')
const editRoute = getRouteApi('/workspace/$orgId/courses/$courseId/questions/$questionId')
const draftRoute = getRouteApi('/workspace/$orgId/courses/$courseId/ai-drafts/$draftId')

/** A choice in the form: key is the row's own (the server's id for a stored choice). */
interface ChoiceDraft {
  key: string
  id?: string
  text: string
  correct: boolean
}

interface Draft {
  kind: QuestionKind
  prompt: string
  choices: ChoiceDraft[]
  partial: boolean
  value: boolean | null
  /** numeric: as typed (a decimal comma is fine). */
  number: string
  tolerance: string
  /** short_text: one accepted answer per row. */
  accepted: { key: string; text: string }[]
  /** word_bag: the wrong words, comma-separated. */
  distractors: string
  /** matching: the pairs; the extra responses one per line. ordering: the items in the right order. */
  pairs: PairDraft[]
  extras: string
  items: ItemDraft[]
  /** essay: the word limit as typed ('' or 0: none); code: its language; both: the grading notes. */
  maxWords: string
  language: string
  guidance: string
  points: string
  tags: string
}

/** At most six decimals, as the server stores them. */
const sixDecimals = (n: number) => Math.abs(n * 1e6 - Math.round(n * 1e6)) <= Math.max(1e-6, Math.abs(n * 1e6) * 1e-15)

const blank = (): Draft => ({
  kind: 'single',
  prompt: '',
  choices: [
    { key: 'n1', text: '', correct: false },
    { key: 'n2', text: '', correct: false },
  ],
  partial: false,
  value: null,
  number: '',
  tolerance: '0',
  accepted: [{ key: 'a1', text: '' }],
  distractors: '',
  pairs: [
    { key: 'p1', premise: '', response: '' },
    { key: 'p2', premise: '', response: '' },
  ],
  extras: '',
  items: [
    { key: 'i1', text: '' },
    { key: 'i2', text: '' },
    { key: 'i3', text: '' },
  ],
  maxWords: '',
  language: 'python',
  guidance: '',
  points: '1',
  tags: '',
})

const draftOf = (q: Question): Draft => ({
  kind: q.kind,
  prompt: q.prompt_md,
  choices: q.choices.map((c) => ({ key: c.id, id: c.id, text: c.text, correct: c.correct })),
  partial: q.partial_credit,
  value: q.value,
  number: q.number === null ? '' : String(q.number),
  tolerance: String(q.tolerance),
  accepted: q.accepted.length ? q.accepted.map((text, i) => ({ key: `s${i}`, text })) : [{ key: 'a1', text: '' }],
  distractors: q.distractors.join(', '),
  pairs: q.pairs.length ? q.pairs.map((p) => ({ key: p.id, id: p.id, premise: p.premise, response: p.response })) : blank().pairs,
  extras: q.kind === 'matching' ? q.distractors.join('\n') : '',
  items: q.items.length ? q.items.map((i) => ({ key: i.id, id: i.id, text: i.text })) : blank().items,
  maxWords: q.max_words ? String(q.max_words) : '',
  language: q.language || 'python',
  guidance: q.guidance,
  points: String(q.points),
  tags: q.tags.join(', '),
})

/** The route's error codes, for a cloze: its blanks and its typed answers are named apart from the word bag's. */
const CLOZE_ERRORS = { ...QUESTION_ERRORS, invalid_blanks: 'questions.error.clozeBlanks', invalid_answer: 'questions.error.clozeAnswer' } as const

/** What the server compares: the form's text fields trimmed as it trims them. */
function inputOf(d: Draft, creating: boolean): QuestionInput {
  const input: QuestionInput = { prompt_md: d.prompt, points: Number(d.points.replace(',', '.')), tags: parseTags(d.tags) }
  if (creating) input.kind = d.kind
  if (d.kind === 'true_false') {
    if (d.value !== null) input.value = d.value
  } else if (d.kind === 'numeric') {
    const n = numberOf(d.number)
    if (n !== null) input.number = n
    input.tolerance = numberOf(d.tolerance || '0') ?? 0
  } else if (d.kind === 'word_bag') {
    input.distractors = parseTags(d.distractors)
  } else if (d.kind === 'matching') {
    input.pairs = d.pairs.map((p) => ({ ...(p.id ? { id: p.id } : {}), premise: partText(p.premise), response: partText(p.response) }))
    input.distractors = [...new Set(extrasOf(d.extras))]
    // The server reads an absent value as false: the switch is always sent.
    input.partial_credit = d.partial
  } else if (d.kind === 'ordering') {
    input.items = d.items.map((i) => ({ ...(i.id ? { id: i.id } : {}), text: partText(i.text) }))
    input.partial_credit = d.partial
  } else if (d.kind === 'cloze') {
    // The prompt as written carries the blanks; the server reads an absent partial_credit as false: the switch is always sent.
    input.partial_credit = d.partial
  } else if (d.kind === 'short_text') {
    input.accepted = d.accepted.map((a) => a.text.trim().replace(/\s+/g, ' ')).filter(Boolean)
  } else if (d.kind === 'essay' || d.kind === 'code') {
    if (d.kind === 'essay') input.max_words = d.maxWords.trim() === '' ? 0 : Number(d.maxWords.trim())
    else input.language = d.language
    input.guidance = d.guidance.replace(/\r\n?/g, '\n').trim()
  } else {
    input.choices = d.choices.map((c) => ({ ...(c.id ? { id: c.id } : {}), text: c.text.trim(), correct: c.correct }))
    if (d.kind === 'multiple') input.partial_credit = d.partial
  }
  return input
}

type Problem = 'prompt' | 'choices' | 'duplicate' | 'answer' | 'number' | 'tolerance' | 'accepted' | 'blanks' | 'distractors' | 'pairs' | 'duplicatePairs' | 'matchExtras' | 'items' | 'duplicateItems' | 'hiddenChars' | 'cloze' | 'maxWords' | 'guidance' | 'points' | 'tags'

/** The first thing the server would refuse, so the form can say it before the request. */
function problemOf(d: Draft, tagsMax = TAGS_MAX): Problem | null {
  if (!d.prompt.trim()) return 'prompt'
  if (d.kind === 'true_false') {
    if (d.value === null) return 'answer'
  } else if (d.kind === 'numeric') {
    const n = numberOf(d.number)
    if (n === null || Math.abs(n) > NUMBER_MAX || !sixDecimals(n)) return 'number'
    const tol = numberOf(d.tolerance || '0')
    if (tol === null || tol < 0 || tol > NUMBER_MAX || !sixDecimals(tol)) return 'tolerance'
  } else if (d.kind === 'short_text') {
    if (!d.accepted.some((a) => a.text.trim())) return 'accepted'
  } else if (d.kind === 'word_bag') {
    const bag = wordBagOf(d.prompt, parseTags(d.distractors))
    if (bag.problem) return bag.problem
  } else if (d.kind === 'matching') {
    const bad = matchingProblem(d.pairs, d.extras)
    if (bad) return bad
  } else if (d.kind === 'ordering') {
    const bad = itemsProblem(d.items)
    if (bad) return bad
  } else if (d.kind === 'cloze') {
    if (parseCloze(d.prompt).problem) return 'cloze'
  } else if (d.kind === 'essay' || d.kind === 'code') {
    const w = d.maxWords.trim()
    if (d.kind === 'essay' && w !== '' && (!/^\d+$/.test(w) || Number(w) > MAX_WORDS)) return 'maxWords'
    if ([...d.guidance.trim()].length > GUIDANCE_MAX) return 'guidance'
  } else {
    const texts = d.choices.map((c) => c.text.trim())
    if (texts.some((x) => !x)) return 'choices'
    if (new Set(texts).size !== texts.length) return 'duplicate'
    const right = d.choices.filter((c) => c.correct).length
    if (d.kind === 'single' ? right !== 1 : right < 1) return 'answer'
  }
  const p = Number(d.points.replace(',', '.'))
  if (!Number.isFinite(p) || p <= 0 || p > POINTS_MAX || Math.abs(p * 100 - Math.round(p * 100)) > 1e-6) return 'points'
  const tags = parseTags(d.tags)
  if (tags.length > tagsMax || tags.some((x) => x.length > TAG_MAX)) return 'tags'
  return null
}

export function NewQuestionPage() {
  const { t } = useI18n()
  const { orgId, courseId } = newRoute.useParams()
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <BankLink orgId={orgId} courseId={courseId} />
      <QuestionForm orgId={orgId} courseId={courseId} question={null} title={t('questions.new')} />
    </ProfessorShell>
  )
}

export function QuestionPage() {
  const { t } = useI18n()
  const { orgId, courseId, questionId } = editRoute.useParams()
  const question = useQuery(questionQuery(courseId, questionId))
  const { owner } = useCourseAccess(courseId)
  const qc = useQueryClient()
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <BankLink orgId={orgId} courseId={courseId} />
      {question.isPending ? (
        <SkeletonText testId="question-loading" lines={6} />
      ) : question.isError ? (
        isApiError(question.error) && question.error.status === 404 ? (
          <EmptyState testId="question-missing" icon="inbox" title={t('questions.missing')} />
        ) : (
          <FormError testId="question-error" message={t(errorMessageKey(question.error))} />
        )
      ) : (
        <>
          <QuestionForm key={question.data.id} orgId={orgId} courseId={courseId} question={question.data} title={t('questions.edit')} description={t(`questions.kind.${question.data.kind}`)} />
          {owner && isManualKind(question.data.kind) && (
            <RubricAttach
              testId="question-rubric"
              orgId={orgId}
              item="question"
              rubric={question.data.rubric ?? null}
              graded={question.data.graded ?? false}
              itemPoints={question.data.points}
              readOnly={false}
              onSet={(id) => setQuestionRubric(qc, courseId, questionId, id)}
              onStale={() => void qc.invalidateQueries({ queryKey: questionKey(courseId, questionId) })}
            />
          )}
        </>
      )}
    </ProfessorShell>
  )
}

/** An AI draft (M9-T04b): read from the course's live drafts; gone once accepted, discarded or expired. */
export function AiDraftPage() {
  const { t } = useI18n()
  const { orgId, courseId, draftId } = draftRoute.useParams()
  const drafts = useQuery(draftsQuery(courseId))
  // Kept once found: the accept removes it from the list while the page navigates away.
  const [found, setFound] = useState<AiDraft | null>(null)
  const draft = found ?? drafts.data?.find((d) => d.id === draftId) ?? null
  if (draft && !found) setFound(draft)
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <BackLink testId="question-back" to="/workspace/$orgId/courses/$courseId/ai-drafts" params={{ orgId, courseId }} search={{}}>
        {t('aiDrafts.backToDrafts')}
      </BackLink>
      {drafts.isPending && !draft ? (
        <SkeletonText testId="question-loading" lines={6} />
      ) : drafts.isError && !draft ? (
        <FormError testId="question-error" message={t(errorMessageKey(drafts.error))} />
      ) : !draft ? (
        <EmptyState testId="question-draft-missing" icon="inbox" title={t('aiGen.draftMissing')} description={t('aiGen.draftMissingHint')} />
      ) : (
        <>
          <QuestionForm key={draft.id} orgId={orgId} courseId={courseId} question={null} aiDraft={draft} title={t('aiGen.draftTitle')} description={t(`questions.kind.${draft.kind}`)} />
        </>
      )}
    </ProfessorShell>
  )
}

function BankLink({ orgId, courseId }: { orgId: string; courseId: string }) {
  const { t } = useI18n()
  return (
    <BackLink testId="question-back" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }} search={{ tab: 'questions' }}>
      {t('questions.backToBank')}
    </BackLink>
  )
}

function QuestionForm({ orgId, courseId, question, aiDraft, title, description }: { orgId: string; courseId: string; question: Question | null; aiDraft?: AiDraft; title: string; description?: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const phone = useIsPhone()
  const [device, setDevice] = useState<PreviewDevice>('desktop')
  const [previewOpen, setPreviewOpen] = useState(false)
  // "Créer et ajouter une autre": the save in flight resets the form instead of leaving the page.
  const another = useRef(false)
  // An AI draft is saved by an accept: a create of its kind, with the tag IA added by the server.
  const fromAi = aiDraft !== undefined
  const creating = question === null && !fromAi
  // A `read` or `copy` collaborator sees the question and cannot change it; an editor does not upload images (the owner's).
  const { owner, canEdit } = useCourseAccess(courseId)
  const readOnly = !canEdit
  const [saved, setSaved] = useState<Draft>(() => (question ? draftOf(question) : aiDraft ? draftOf(questionOfDraft(aiDraft)) : blank()))
  const [draft, setDraft] = useState<Draft>(saved)
  // Shown once the professor has tried to save: an untouched new form is not "in error".
  const [tried, setTried] = useState(false)
  const nextKey = useRef(10)
  const setAccepted = (key: string, text: string) => setDraft((d) => ({ ...d, accepted: d.accepted.map((a) => (a.key === key ? { ...a, text } : a)) }))
  const dirty = creating || fromAi || JSON.stringify(inputOf(draft, false)) !== JSON.stringify(inputOf(saved, false))
  // A typed IA is left to the server (it adds it first): not counted, not sent.
  const problem = fromAi ? problemOf({ ...draft, tags: withoutAiTag(parseTags(draft.tags)).join(', ') }, TAGS_MAX - 1) : problemOf(draft)
  const save = useMutation({
    mutationFn: () => {
      if (aiDraft) {
        const input = inputOf(draft, false)
        return acceptDraft(qc, courseId, aiDraft.id, { ...input, tags: withoutAiTag(input.tags) })
      }
      return question ? updateQuestion(qc, courseId, question.id, inputOf(draft, false)) : createQuestion(qc, courseId, inputOf(draft, true))
    },
    onSuccess: (q) => {
      if (fromAi) {
        // An accept leaves the draft's review (the bank's list is read again by the accept).
        toast.push({ kind: 'success', message: t('aiGen.accepted') })
        void navigate({ to: '/workspace/$orgId/courses/$courseId/ai-drafts', params: { orgId, courseId }, search: {} })
        return
      }
      if (creating && another.current) {
        // A new question of the same kind, keeping the points, the tags and the switches.
        another.current = false
        toast.push({ kind: 'success', message: t('questions.created') })
        const fresh = blank()
        setDraft((d) => ({ ...fresh, kind: d.kind, partial: d.partial, language: d.language, points: d.points, tags: d.tags }))
        setTried(false)
        save.reset()
        window.scrollTo?.({ top: 0 })
        form.current?.querySelector<HTMLTextAreaElement>('[data-testid="question-prompt"]')?.focus()
        return
      }
      if (creating) {
        // Owner rule: after a create, the list without filters.
        toast.push({ kind: 'success', message: t('questions.created') })
        void navigate({ to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId }, search: { tab: 'questions' } })
        return
      }
      // Owner rule: after an edit, the item's page (this one), with the choices' ids as stored.
      const next = draftOf(q)
      setSaved(next)
      setDraft(next)
      setTried(false)
      toast.push({ kind: 'success', message: t('questions.saved') })
    },
    onError: () => {
      another.current = false
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (problem || !dirty || save.isPending) return
    another.current = false
    save.mutate()
  }
  const submitAnother = () => {
    setTried(true)
    if (problem || save.isPending) return
    another.current = true
    save.mutate()
  }
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))
  const setChoice = (key: string, patch: Partial<ChoiceDraft>) => setDraft((d) => ({ ...d, choices: d.choices.map((c) => (c.key === key ? { ...c, ...patch } : c)) }))
  const setKind = (kind: QuestionKind) =>
    setDraft((d) => {
      // Single keeps one right choice only: the first ticked.
      const first = d.choices.find((c) => c.correct)?.key
      // Matching, ordering and cloze start with partial credit on (the default of the form).
      const withPartial = (k: QuestionKind) => k === 'matching' || k === 'ordering' || k === 'cloze'
      const partial = withPartial(kind) ? true : withPartial(d.kind) ? false : d.partial
      return { ...d, kind, partial, choices: kind === 'single' ? d.choices.map((c) => ({ ...c, correct: c.key === first })) : d.choices }
    })
  const markRight = (key: string, on: boolean) =>
    setDraft((d) => ({ ...d, choices: d.choices.map((c) => (d.kind === 'single' ? { ...c, correct: c.key === key } : c.key === key ? { ...c, correct: on } : c)) }))
  // After a move, the same button of the moved choice keeps the focus (the other one at an end, where it is disabled).
  const form = useRef<HTMLFormElement>(null)
  const focusAfter = useRef<{ key: string; by: -1 | 1 } | null>(null)
  useEffect(() => {
    const moved = focusAfter.current
    if (!moved) return
    focusAfter.current = null
    const i = draft.choices.findIndex((c) => c.key === moved.key)
    const button = (which: 'up' | 'down') => form.current?.querySelector<HTMLButtonElement>(`[data-testid="question-choice-${i}-${which}"]`)
    const [first, second] = moved.by === -1 ? (['up', 'down'] as const) : (['down', 'up'] as const)
    const target = button(first)
    ;(target && !target.disabled ? target : button(second))?.focus()
  }, [draft.choices])
  const move = (index: number, by: -1 | 1) => {
    const key = draft.choices[index]?.key
    if (key) focusAfter.current = { key, by }
    setDraft((d) => {
      const choices = [...d.choices]
      const j = index + by
      if (j < 0 || j >= choices.length) return d
      ;[choices[index], choices[j]] = [choices[j]!, choices[index]!]
      return { ...d, choices }
    })
  }
  const error =
    tried && problem
      ? problem === 'cloze'
        ? clozeProblemText(t, parseCloze(draft.prompt).problem)
        : t(fromAi && problem === 'tags' ? 'aiGen.error.tags' : `questions.error.${problem}`)
      : save.isError
        ? t(errorMessageKey(save.error, fromAi ? DRAFT_ERRORS : draft.kind === 'matching' ? { ...QUESTION_ERRORS, invalid_distractors: 'questions.error.matchExtras' } : draft.kind === 'cloze' ? CLOZE_ERRORS : QUESTION_ERRORS))
        : null
  const cancelTo = () => void navigate({ to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId }, search: { tab: 'questions' } })
  const size = phone ? 'lg' : 'md'
  const buttons = (
    <>
      {creating || fromAi ? (
        <Button testId="question-cancel" variant="secondary" size={size} className={phone ? 'flex-1' : undefined} onClick={cancelTo}>
          {t('common.cancel')}
        </Button>
      ) : (
        <Button
          testId="question-reset"
          variant="secondary"
          size={size}
          className={phone ? 'flex-1' : undefined}
          disabled={!dirty || save.isPending}
          onClick={() => {
            setDraft(saved)
            setTried(false)
            save.reset()
          }}
        >
          {t('common.cancel')}
        </Button>
      )}
      {creating && !phone && (
        <Button testId="question-save-another" variant="secondary" disabled={save.isPending} onClick={submitAnother}>
          {t('qeditor.createAnother')}
        </Button>
      )}
      <Button testId="question-save" type="submit" size={size} className={phone ? 'flex-1' : undefined} disabled={!dirty} loading={save.isPending}>
        {fromAi ? t('aiGen.acceptToBank') : creating ? t('common.create') : t('common.save')}
      </Button>
    </>
  )
  const previewQuestion = {
    kind: draft.kind,
    prompt: draft.prompt,
    choices: draft.choices.map((c) => c.text),
    points: draft.points,
    maxWords: draft.maxWords,
    language: draft.language,
  }
  const card = 'rounded-2xl border border-border bg-surface shadow-sm max-md:rounded-xl'
  return (
    <form ref={form} data-testid="question-form" noValidate onSubmit={submit} className="flex min-w-0 flex-col">
      <PageHeader testId="question-header" title={title} description={description} actions={!readOnly && !phone ? <div data-testid="question-actions" className="flex flex-wrap items-center gap-2">{buttons}</div> : undefined} />
      <fieldset data-testid="question-fields" disabled={readOnly} className="m-0 contents min-w-0 border-0 p-0">
      {creating && (
        <section data-testid="question-kind-card" aria-labelledby={phone ? undefined : 'question-kind-title'} className={cn(phone ? '-mx-4 mb-4 min-w-0 border-y border-border bg-surface' : cn(card, 'mb-4 p-5'))}>
          {!phone && (
            <div data-testid="question-kind-heading" className="mb-3 flex items-baseline justify-between gap-2">
              <h2 id="question-kind-title" data-testid="question-kind-title" className="text-heading-lg font-semibold">
                {t('qeditor.kindTitle')}
              </h2>
              <span data-testid="question-kind-hint" className="text-caption text-fg-muted">
                {t('questions.field.kindHint')}
              </span>
            </div>
          )}
          <QuestionKindPicker value={draft.kind} onChange={setKind} phone={phone} />
        </section>
      )}
      <div data-testid="question-layout" className="flex flex-wrap items-start gap-4">
      <section data-testid="question-main" aria-label={t('qeditor.contentTitle')} className={cn(card, 'flex min-w-0 flex-[999_1_32rem] flex-col gap-5 p-5 max-md:p-4')}>
      {!phone && (
        <h2 data-testid="question-main-title" className="text-heading-lg font-semibold">
          {t(creating ? 'qeditor.contentTitleNumbered' : 'qeditor.contentTitle')}
        </h2>
      )}
      <Suspense fallback={<SkeletonText testId="question-editor-loading" lines={6} />}>
        <MarkdownEditor
          testId="question-prompt"
          label={t('questions.field.prompt')}
          hint={draft.kind === 'word_bag' ? t('questions.field.wordBagHint') : draft.kind === 'cloze' ? t('questions.cloze.promptHint') : undefined}
          value={draft.prompt}
          maxLength={PROMPT_MAX}
          rows={7}
          onChange={(prompt) => set({ prompt })}
          onImage={owner ? async (file) => (await uploadCourseFile(courseId, file, true)).url : undefined}
          imageError={(err) => t(errorMessageKey(err, ITEM_ERRORS))}
        />
      </Suspense>
      {draft.kind === 'true_false' ? (
        <fieldset data-testid="question-value" className="flex min-w-0 flex-col gap-2">
          <legend data-testid="question-value-legend" className="mb-2 text-sm font-medium">
            {t('questions.field.value')}
          </legend>
          <div data-testid="question-value-options" className="flex flex-wrap gap-2">
            {([true, false] as const).map((v) => {
              const id = `question-value-${v ? 'true' : 'false'}`
              return (
                <label
                  key={id}
                  data-testid={`${id}-option`}
                  className="flex min-h-11 cursor-pointer items-center gap-2 rounded-xl border border-border-strong px-4 text-sm font-medium has-checked:border-brand has-checked:bg-brand-subtle has-checked:text-accent"
                >
                  <input data-testid={id} type="radio" name="question-value" className="size-4 accent-brand" checked={draft.value === v} onChange={() => set({ value: v })} />
                  <span data-testid={`${id}-label`}>{t(v ? 'questions.true' : 'questions.false')}</span>
                </label>
              )
            })}
          </div>
        </fieldset>
      ) : draft.kind === 'numeric' ? (
        <fieldset data-testid="question-numeric" className="flex min-w-0 flex-col gap-2">
          <legend data-testid="question-numeric-legend" className="mb-2 text-sm font-medium">
            {t('questions.field.value')}
          </legend>
          <div data-testid="question-numeric-fields" className="grid gap-4 sm:grid-cols-[12rem_12rem]">
            <Input testId="question-number" label={t('questions.field.number')} inputMode="decimal" dir="ltr" value={draft.number} maxLength={24} onChange={(e) => set({ number: e.target.value })} />
            <Input
              testId="question-tolerance"
              label={t('questions.field.tolerance')}
              inputMode="decimal"
              dir="ltr"
              value={draft.tolerance}
              maxLength={24}
              onChange={(e) => set({ tolerance: e.target.value })}
            />
          </div>
          <p data-testid="question-numeric-hint" className="text-sm text-fg-muted">
            {t('questions.field.numericHint')}
          </p>
        </fieldset>
      ) : draft.kind === 'essay' || draft.kind === 'code' ? (
        <fieldset data-testid="question-manual" className="flex min-w-0 flex-col gap-4">
          <legend data-testid="question-manual-legend" className="mb-1 text-sm font-medium">
            {t('questions.field.manual')}
          </legend>
          <p data-testid="question-manual-hint" className="text-sm text-fg-muted">
            {t(draft.kind === 'essay' ? 'questions.field.essayHint' : 'questions.field.codeHint')}
          </p>
          {draft.kind === 'essay' ? (
            <div data-testid="question-max-words-row" className="max-w-xs">
              <Input
                testId="question-max-words"
                label={t('questions.field.maxWords')}
                hint={t('questions.field.maxWordsHint')}
                inputMode="numeric"
                dir="ltr"
                value={draft.maxWords}
                maxLength={5}
                onChange={(e) => set({ maxWords: e.target.value })}
              />
            </div>
          ) : (
            <div data-testid="question-language-row" className="max-w-xs">
              <Select
                testId="question-language"
                label={t('questions.field.language')}
                value={draft.language}
                options={CODE_LANGUAGES.map(([value, name]) => ({ value, label: name || t('questions.language.plaintext') }))}
                onChange={(e) => set({ language: e.target.value })}
              />
            </div>
          )}
          <Textarea
            testId="question-guidance"
            label={t('questions.field.guidance')}
            hint={t('questions.field.guidanceHint')}
            dir="auto"
            rows={4}
            value={draft.guidance}
            maxLength={GUIDANCE_MAX}
            onChange={(e) => set({ guidance: e.target.value })}
          />
        </fieldset>
      ) : draft.kind === 'matching' ? (
        <MatchingFields
          pairs={draft.pairs}
          extras={draft.extras}
          partial={draft.partial}
          onPairs={(u) => setDraft((d) => ({ ...d, pairs: typeof u === 'function' ? u(d.pairs) : u }))}
          onExtras={(extras) => set({ extras })}
          onPartial={(partial) => set({ partial })}
          newKey={() => `p${nextKey.current++}`}
        />
      ) : draft.kind === 'ordering' ? (
        <OrderingFields
          items={draft.items}
          partial={draft.partial}
          onItems={(u) => setDraft((d) => ({ ...d, items: typeof u === 'function' ? u(d.items) : u }))}
          onPartial={(partial) => set({ partial })}
          newKey={() => `i${nextKey.current++}`}
        />
      ) : draft.kind === 'cloze' ? (
        <ClozeFields prompt={draft.prompt} partial={draft.partial} onPartial={(partial) => set({ partial })} />
      ) : draft.kind === 'word_bag' ? (
        <WordBagFields key={draft.kind} prompt={draft.prompt} distractors={draft.distractors} onDistractors={(distractors) => set({ distractors })} />
      ) : draft.kind === 'short_text' ? (
        <fieldset data-testid="question-accepted" className="flex min-w-0 flex-col gap-2">
          <legend data-testid="question-accepted-legend" className="text-sm font-medium">
            {t('questions.field.accepted')}
          </legend>
          <p data-testid="question-accepted-hint" className="mb-1 text-sm text-fg-muted">
            {t('questions.field.acceptedHint')}
          </p>
          <ol data-testid="question-accepted-list" className="flex flex-col gap-2">
            {draft.accepted.map((a, i) => {
              const id = `question-accepted-${i}`
              const n = i + 1
              return (
                <li key={a.key} data-testid={id} className="flex items-center gap-2">
                  <input
                    data-testid={`${id}-text`}
                    aria-label={t('questions.accepted.text', { n })}
                    placeholder={t('questions.accepted.text', { n })}
                    dir="auto"
                    value={a.text}
                    maxLength={ANSWER_TEXT_MAX}
                    onChange={(e) => setAccepted(a.key, e.target.value)}
                    className="min-h-10 min-w-0 flex-1 rounded-lg border border-border-strong bg-surface px-3 text-sm text-fg max-sm:min-h-12 max-sm:text-base shadow-xs transition-[border-color,box-shadow] duration-150 ease-out placeholder:text-fg-muted hover:border-fg-muted/40 focus-visible:border-ring focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none"
                  />
                  <Button
                    testId={`${id}-remove`}
                    variant="ghost"
                    size="icon"
                    className="size-9"
                    disabled={draft.accepted.length <= 1}
                    aria-label={t('questions.accepted.remove', { n })}
                    onClick={() => setDraft((d) => ({ ...d, accepted: d.accepted.filter((x) => x.key !== a.key) }))}
                  >
                    <Icon testId={`${id}-remove-icon`} name="trash" className="size-4" />
                  </Button>
                </li>
              )
            })}
          </ol>
          <div data-testid="question-accepted-add-row">
            <Button
              testId="question-accepted-add"
              variant="secondary"
              size="sm"
              disabled={draft.accepted.length >= ACCEPTED_MAX}
              onClick={() => setDraft((d) => ({ ...d, accepted: [...d.accepted, { key: `a${nextKey.current++}`, text: '' }] }))}
            >
              <Icon testId="question-accepted-add-icon" name="plus" className="size-4" />
              {t('questions.accepted.add')}
            </Button>
          </div>
        </fieldset>
      ) : (
        <fieldset data-testid="question-choices" className="flex min-w-0 flex-col gap-2">
          <legend data-testid="question-choices-legend" className="text-sm font-medium">
            {t('questions.field.choices')}
          </legend>
          <p data-testid="question-choices-hint" className="mb-1 text-sm text-fg-muted">
            {t(draft.kind === 'single' ? 'questions.field.choicesHintSingle' : 'questions.field.choicesHintMultiple')}
          </p>
          <ol data-testid="question-choices-list" className="flex min-w-0 flex-col gap-2">
            {draft.choices.map((c, i) => {
              const id = `question-choice-${i}`
              const n = i + 1
              return (
                <li
                  key={c.key}
                  data-testid={id}
                  className={cn(
                    'flex min-h-11.5 items-center gap-2.5 rounded-xl border ps-3 pe-1 focus-within:shadow-glow',
                    c.correct ? 'border-success bg-success-subtle' : 'border-border bg-surface',
                  )}
                >
                  <input
                    data-testid={`${id}-correct`}
                    type={draft.kind === 'single' ? 'radio' : 'checkbox'}
                    name="question-correct"
                    aria-label={t('questions.choice.correct', { n })}
                    title={t('questions.choice.correct', { n })}
                    className="size-5 shrink-0 accent-success"
                    checked={c.correct}
                    onChange={(e) => markRight(c.key, e.target.checked)}
                  />
                  <input
                    data-testid={`${id}-text`}
                    aria-label={t('questions.choice.text', { n })}
                    placeholder={t('questions.choice.text', { n })}
                    dir="auto"
                    value={c.text}
                    maxLength={CHOICE_TEXT_MAX}
                    onChange={(e) => setChoice(c.key, { text: e.target.value })}
                    className="min-h-10 min-w-0 flex-1 bg-transparent text-body text-fg placeholder:text-fg-muted focus-visible:outline-hidden max-sm:text-base"
                  />
                  {c.correct && (
                    <span data-testid={`${id}-badge`} className="shrink-0 text-micro font-semibold text-success-fg max-md:hidden">
                      {t('qeditor.rightAnswer')}
                    </span>
                  )}
                  <div data-testid={`${id}-actions`} className="flex shrink-0 items-center pointer-coarse:gap-3">
                    <Button testId={`${id}-up`} variant="ghost" size="icon" className="size-9" disabled={i === 0} aria-label={t('questions.choice.up', { n })} onClick={() => move(i, -1)}>
                      <Icon testId={`${id}-up-icon`} name="chevronUp" className="size-4" />
                    </Button>
                    <Button
                      testId={`${id}-down`}
                      variant="ghost"
                      size="icon"
                      className="size-9"
                      disabled={i === draft.choices.length - 1}
                      aria-label={t('questions.choice.down', { n })}
                      onClick={() => move(i, 1)}
                    >
                      <Icon testId={`${id}-down-icon`} name="chevronDown" className="size-4" />
                    </Button>
                    <Button
                      testId={`${id}-remove`}
                      variant="ghost"
                      size="icon"
                      className="size-9"
                      disabled={draft.choices.length <= CHOICES_MIN}
                      aria-label={t('questions.choice.remove', { n })}
                      onClick={() => setDraft((d) => ({ ...d, choices: d.choices.filter((x) => x.key !== c.key) }))}
                    >
                      <Icon testId={`${id}-remove-icon`} name="trash" className="size-4" />
                    </Button>
                  </div>
                </li>
              )
            })}
          </ol>
          <div data-testid="question-choices-add-row">
            <Button
              testId="question-choice-add"
              variant="secondary"
              size="sm"
              disabled={draft.choices.length >= CHOICES_MAX}
              onClick={() => setDraft((d) => ({ ...d, choices: [...d.choices, { key: `n${nextKey.current++}`, text: '', correct: false }] }))}
            >
              <Icon testId="question-choice-add-icon" name="plus" className="size-4" />
              {t('questions.choice.add')}
            </Button>
          </div>
          {draft.kind === 'multiple' && (
            <div data-testid="question-partial-row" className="mt-2">
              <Checkbox testId="question-partial" label={t('questions.field.partial')} hint={t('questions.field.partialHint')} checked={draft.partial} onChange={(e) => set({ partial: e.target.checked })} />
            </div>
          )}
        </fieldset>
      )}
      <div data-testid="question-extra" className="grid grid-cols-[7.5rem_minmax(0,1fr)] gap-4 sm:grid-cols-[10rem_minmax(0,1fr)]">
        <Input
          testId="question-points"
          label={t('questions.field.points')}
          inputMode="decimal"
          dir="ltr"
          value={draft.points}
          maxLength={6}
          onChange={(e) => set({ points: e.target.value })}
        />
        <div data-testid="question-tags-box" className="flex flex-col gap-2">
          <Input testId="question-tags" label={t('questions.field.tags')} hint={fromAi ? t('aiGen.tagsHint') : t('questions.field.tagsHint')} dir="auto" value={draft.tags} maxLength={500} onChange={(e) => set({ tags: e.target.value })} />
          {parseTags(draft.tags).length > 0 && (
            <ul data-testid="question-tags-chips" aria-label={t('questions.field.tags')} className="flex flex-wrap gap-1.5">
              {parseTags(draft.tags).map((tag, i) => (
                <li key={`${i}-${tag}`} data-testid={`question-tags-chip-${i}`}>
                  <Badge testId={`question-tags-chip-${i}-badge`} tone="neutral">
                    {tag}
                  </Badge>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
      </section>
      {!phone && (
        <aside data-testid="question-preview" aria-label={t('qeditor.preview.title')} className="flex min-w-0 flex-[1_1_22rem] flex-col gap-3 rounded-2xl bg-neutral-subtle p-5 lg:sticky lg:top-4 lg:max-w-[28.75rem]">
          <div data-testid="question-preview-heading" className="flex items-center justify-between gap-2">
            <h2 data-testid="question-preview-title" className="text-micro font-semibold tracking-wider text-fg-muted uppercase">
              {t('qeditor.preview.title')}
            </h2>
            <SegmentedControl
              testId="question-preview-device"
              label={t('qeditor.preview.device')}
              size="sm"
              value={device}
              onChange={(v) => setDevice(v === 'phone' ? 'phone' : 'desktop')}
              options={[
                { value: 'desktop', label: t('qeditor.preview.desktop') },
                { value: 'phone', label: t('qeditor.preview.phone') },
              ]}
            />
          </div>
          <QuestionPreview question={previewQuestion} device={device} />
        </aside>
      )}
      {phone && (
        <section data-testid="question-preview-row" className={cn(card, 'w-full')}>
          <button
            data-testid="question-preview-toggle"
            type="button"
            aria-expanded={previewOpen}
            aria-controls="question-preview-panel"
            onClick={() => setPreviewOpen((o) => !o)}
            className="flex min-h-12 w-full items-center gap-2 rounded-xl px-4 text-start text-body font-semibold"
          >
            <Icon testId="question-preview-toggle-icon" name="eye" size={16} />
            <span data-testid="question-preview-toggle-label" className="flex-1">
              {t('qeditor.preview.title')}
            </span>
            <Icon testId="question-preview-toggle-chevron" name={previewOpen ? 'chevronUp' : 'chevronRight'} size={16} mirror={!previewOpen} />
          </button>
          {previewOpen && (
            <div data-testid="question-preview-panel" id="question-preview-panel" className="bg-neutral-subtle p-3">
              <QuestionPreview question={previewQuestion} device="phone" />
            </div>
          )}
        </section>
      )}
      </div>
      </fieldset>
      {error && (
        <div data-testid="question-save-error-slot" className="mt-4">
          <FormError testId="question-save-error" message={error} />
        </div>
      )}
      {!readOnly && phone && (
        <StickyActionBar testId="question-actions" className="-mx-4 mt-4">
          {buttons}
        </StickyActionBar>
      )}
    </form>
  )
}

/** A word-bag question's part of the form: the distractors, and the question as a student will answer it. */
function WordBagFields({ prompt, distractors, onDistractors }: { prompt: string; distractors: string; onDistractors: (v: string) => void }) {
  const { t } = useI18n()
  const bag = useMemo(() => wordBagOf(prompt, parseTags(distractors)), [prompt, distractors])
  // The preview's answer: forgotten when the bag changes (its ids are positions).
  const shape = bag.words.map((w) => w.id + w.text).join('|')
  const [answer, setAnswer] = useState<{ shape: string; value: string[] }>({ shape, value: [] })
  const value = answer.shape === shape ? answer.value : []
  const filled = value.filter(Boolean).length
  const right = bag.key.filter((id, i) => value[i] && bag.words.find((w) => w.id === value[i])?.text === bag.words.find((w) => w.id === id)?.text).length
  return (
    <fieldset data-testid="question-wordbag" className="flex flex-col gap-4">
      <legend data-testid="question-wordbag-legend" className="sr-only">
        {t('questions.kind.word_bag')}
      </legend>
      <Input
        testId="question-distractors"
        label={t('questions.field.distractors')}
        hint={t('questions.field.distractorsHint')}
        dir="auto"
        value={distractors}
        maxLength={1500}
        onChange={(e) => onDistractors(e.target.value)}
      />
      <section data-testid="question-wordbag-preview" aria-label={t('questions.field.studentPreview')} className="flex flex-col gap-3 rounded-xl border border-border p-4">
        <div data-testid="question-wordbag-preview-heading" className="flex flex-wrap items-baseline justify-between gap-2">
          <h2 data-testid="question-wordbag-preview-title" className="text-sm font-semibold">
            {t('questions.field.studentPreview')}
          </h2>
          {bag.key.length > 0 && filled > 0 && (
            <span data-testid="question-wordbag-preview-score" className="text-sm tabular-nums text-fg-muted">
              {t('questions.field.previewScore', { right, total: bag.key.length })}
            </span>
          )}
        </div>
        {bag.key.length === 0 ? (
          <p data-testid="question-wordbag-preview-empty" className="text-sm text-fg-muted">
            {t('questions.field.wordBagHint')}
          </p>
        ) : (
          <Suspense fallback={<SkeletonText testId="question-wordbag-preview-loading" lines={3} />}>
            <WordBagAnswer testId="wordbag" prompt={bag.prompt} words={bag.words} value={value} onChange={(v) => setAnswer({ shape, value: v })} />
          </Suspense>
        )}
      </section>
    </fieldset>
  )
}
