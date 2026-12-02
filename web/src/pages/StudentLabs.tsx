// A student's labs (M4-T02a): the class page's "TP" card (the labs open to
// them, due first) and a lab's page: its instructions, documents and
// exercises, and the answers (M4-T02b). A live lab (M4-T03) shows its
// released exercises and takes answers only from a student present in its
// session. The professor's quick feedback (M4-T05) shows on each exercise,
// live (the lab is read again on the lab.feedback event), until a newer
// version clears it. A lab reopened for the student (M4-T06) shows as open
// for them, with its date, and takes their answers until then.
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { useSocket } from '../realtime/socket-context'
import { InfoBanner } from '../ui/InfoBanner'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { askHelp, HELP_NOTE_MAX, sendDrafting, withdrawHelp } from '../workspace/lab-live-api'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { ClassTimeZone } from '../app/ClassTimeZone'
import { StudentShell } from '../app/StudentShell'
import { myClassQuery } from '../auth/student-classes-api'
import {
  ANSWER_FILE_BYTES,
  ANSWER_FILES_MAX,
  ANSWER_MAX,
  myLabQuery,
  saveAnswer,
  uploadAnswerFile,
  type LabAnswer,
  type MyLab,
  type MyLabExercise,
  type MyLabSummary,
} from '../auth/student-labs-api'
import { formatBytes } from '../i18n/format'
import type { MessageKey } from '../i18n/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Textarea } from '../ui/Textarea'
import { Icon } from '../ui/Icon'
import { useNow } from '../ui/useNow'
import { SkeletonText } from '../ui/Skeleton'
import type { LabFeedback, LabFile } from '../workspace/labs-api'

// The renderer's chunk is asked for as soon as this page's module loads, in
// parallel with the lab's data (M4-T09d: Lighthouse's layout shift, 0.08).
const loadMarkdown = () => import('../markdown/Markdown')
const markdownChunk = loadMarkdown()
// A failed preload is retried when a block renders; never an unhandled rejection.
markdownChunk.catch(() => undefined)
const Markdown = lazy(() => markdownChunk.catch(loadMarkdown))

/** The class page's "TP" card (its data loaded with the page's): nothing when the class has no lab for the student. */
export function LabsCard({ classId, data: list }: { classId: string; data: UseQueryResult<MyLabSummary[]> }) {
  const { t } = useI18n()
  const fmt = useFormat()
  // Re-rendered when a running reopen ends (M4-T06).
  const now = useNow(list.data?.map((l) => l.extension_until) ?? [])
  if (list.isError) return <FormError testId="student-labs-error" message={t(errorMessageKey(list.error))} />
  if (!list.data || list.data.length === 0) return null
  return (
    <section data-testid="student-labs" aria-labelledby="student-labs-title" className="mb-4 rounded-2xl border border-border bg-surface shadow-sm">
      <h2 id="student-labs-title" data-testid="student-labs-title" className="border-b border-border px-4 py-3 font-semibold">
        {t('class.tab.labs')}
      </h2>
      <ul data-testid="student-labs-list" className="divide-y divide-border">
        {list.data.map((l) => {
          const reopened = reopenedUntil(l.extension_until, now)
          return (
            <li key={l.id} data-testid={`student-lab-${l.id}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-3">
              <Link
                data-testid={`student-lab-${l.id}-open`}
                to="/home/classes/$classId/labs/$labId"
                params={{ classId, labId: l.id }}
                dir="auto"
                className="min-w-0 flex-1 basis-48 truncate text-sm font-medium hover:text-accent"
              >
                {l.title}
              </Link>
              {l.kind === 'live' && (
                <Badge testId={`student-lab-${l.id}-kind`} tone="brand">
                  {t('labs.kind.live')}
                </Badge>
              )}
              <Badge testId={`student-lab-${l.id}-state`} tone={l.state === 'open' || reopened ? 'success' : 'warning'}>
                {reopened ? t('labs.extension.openForYou') : t(`labs.state.${l.state}`)}
              </Badge>
              <span data-testid={`student-lab-${l.id}-meta`} className="text-xs tabular-nums text-fg-muted">
                {t('labs.exercisesCount', { count: l.exercises })}
                {reopened
                  ? ` · ${t('labs.extension.until', { date: fmt.dateTime(reopened, 'short') })}`
                  : l.closes_at
                    ? ` · ${t('labs.dueOn', { date: fmt.dateTime(l.closes_at, 'short') })}`
                    : ''}
              </span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function FileLink({ testId, file }: { testId: string; file: LabFile }) {
  const fmt = useFormat()
  return (
    <a data-testid={testId} href={file.url} target="_blank" rel="noreferrer" dir="auto" className="inline-flex min-w-0 items-center gap-1 truncate text-sm font-medium text-accent hover:underline">
      <Icon testId={`${testId}-icon`} name="inbox" className="size-4 shrink-0" />
      {file.name} <span data-testid={`${testId}-size`} className="text-xs font-normal tabular-nums text-fg-muted">({formatBytes(fmt, file.size)})</span>
    </a>
  )
}

/** A lab's page (`/home/classes/$classId/labs/$labId`). */
export function StudentLabPage() {
  // The class's dates in its org's zone (M7-T09), the shell's included.
  const { classId } = useParams({ from: '/home/classes/$classId/labs/$labId' })
  return (
    <ClassTimeZone classId={classId}>
      <StudentLabPageIn />
    </ClassTimeZone>
  )
}

function StudentLabPageIn() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { classId, labId } = useParams({ from: '/home/classes/$classId/labs/$labId' })
  const cls = useQuery(myClassQuery(classId))
  const lab = useQuery(myLabQuery(classId, labId))
  // Re-rendered when the reopen ends (M4-T06): the form closes on time.
  const now = useNow([lab.data?.extension_until])
  const reopened = reopenedUntil(lab.data?.extension_until, now)
  return (
    <StudentShell testId="student-lab-shell" activeId="classes">
      <div data-testid="student-lab-top" className="mb-2">
        <Link data-testid="student-lab-back" to="/home/classes/$classId" params={{ classId }} search={{ tab: 'labs' }} className="inline-flex items-center gap-1 text-sm text-fg-muted hover:text-fg">
          <Icon testId="student-lab-back-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
          {cls.data?.title ?? t('nav.classes')}
        </Link>
      </div>
      {lab.isPending ? (
        <SkeletonText testId="student-lab-loading" lines={6} />
      ) : lab.isError ? (
        isApiError(lab.error) && lab.error.status === 404 ? (
          <PageHeader testId="student-lab-missing" title={t('labs.missing')} />
        ) : (
          <FormError testId="student-lab-error" message={t(errorMessageKey(lab.error))} />
        )
      ) : (
        <article data-testid="student-lab" className="flex flex-col gap-4">
          <PageHeader
            testId="student-lab-header"
            title={lab.data.title}
            description={
              reopened
                ? t('labs.extension.until', { date: fmt.dateTime(reopened, 'long') })
                : lab.data.closes_at
                  ? t('labs.dueOn', { date: fmt.dateTime(lab.data.closes_at, 'long') })
                  : undefined
            }
            actions={
              <Badge testId="student-lab-state" tone={lab.data.state === 'open' || reopened ? 'success' : 'warning'}>
                {reopened ? t('labs.extension.openForYou') : t(`labs.state.${lab.data.state}`)}
              </Badge>
            }
          />
          {reopened && (
            <p data-testid="student-lab-extension" role="status" className="rounded-lg bg-success-subtle px-3 py-2 text-sm text-success-fg">
              {t('labs.extension.notice', { date: fmt.dateTime(reopened, 'long') })}
            </p>
          )}
          {lab.data.state === 'closed' && !reopened && (
            <p data-testid="student-lab-closed" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
              {t('labs.studentClosed')}
            </p>
          )}
          {lab.data.state === 'open' && lab.data.present === false && !reopened && (
            <p data-testid="student-lab-not-present" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
              {t('labs.notPresent')}
            </p>
          )}
          {/* One boundary for every Markdown block: the lab appears in one
              pass, not block by block as each renders (layout shift). */}
          {lab.data.kind === 'live' && lab.data.state === 'open' && lab.data.present === true && !(cls.data?.read_only ?? false) && <LiveTools classId={classId} lab={lab.data} />}
          {lab.data.kind === 'live' && lab.data.room_message && <RoomMessageBanner message={lab.data.room_message} />}
          <Suspense fallback={<SkeletonText testId="student-lab-body-loading" lines={8} />}>
            {lab.data.body_md !== '' && (
              <div data-testid="student-lab-body" className="rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-6">
                <Markdown testId="student-lab-content" source={lab.data.body_md} />
              </div>
            )}
            {lab.data.files.length > 0 && (
              <section data-testid="student-lab-files" aria-labelledby="student-lab-files-title" className="rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-6">
                <h2 id="student-lab-files-title" data-testid="student-lab-files-title" className="mb-2 font-semibold">
                  {t('labs.files')}
                </h2>
                <ul data-testid="student-lab-files-list" className="flex flex-col gap-2">
                  {lab.data.files.map((f) => (
                    <li key={f.id} data-testid={`student-lab-file-${f.id}`}>
                      <FileLink testId={`student-lab-file-${f.id}-link`} file={f} />
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {lab.data.kind === 'live' && lab.data.state === 'open' && lab.data.exercises.length === 0 && (
              <p data-testid="student-lab-waiting" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
                {t('labs.liveWaiting')}
              </p>
            )}
            <ol data-testid="student-lab-exercises" className="flex flex-col gap-4">
              {lab.data.exercises.map((e) => (
                <li key={e.id} data-testid={`student-lab-exercise-${e.id}`} className="rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-6">
                  <h2 data-testid={`student-lab-exercise-${e.id}-title`} dir="auto" className="mb-2 font-semibold">
                    {t('labs.exerciseNumber', { n: e.position + 1 })} · {e.title}
                  </h2>
                  {e.answer?.feedback && !e.answer.feedback.cleared && <AnswerFeedback testId={`student-lab-exercise-${e.id}-feedback`} feedback={e.answer.feedback} />}
                  {e.body_md !== '' && <Markdown testId={`student-lab-exercise-${e.id}-body`} source={e.body_md} />}
                  {e.file && (
                    <div data-testid={`student-lab-exercise-${e.id}-file`} className="mt-2">
                      <FileLink testId={`student-lab-exercise-${e.id}-file-link`} file={e.file} />
                    </div>
                  )}
                  <AnswerForm
                    key={e.id}
                    classId={classId}
                    labId={lab.data.id}
                    live={lab.data.kind === 'live'}
                    exercise={e}
                    open={(reopened !== null || (lab.data.state === 'open' && lab.data.present !== false && !pastDue(lab.data.closes_at))) && !(cls.data?.read_only ?? false)}
                  />
                </li>
              ))}
            </ol>
          </Suspense>
        </article>
      )}
    </StudentShell>
  )
}

const HELP_ERRORS: Partial<Record<string, MessageKey>> = {
  help_pending: 'student.help.errorPending',
  help_limit: 'student.help.errorLimit',
  not_present: 'labs.answerNotPresent',
  lab_closed: 'labs.answerClosed',
  class_read_only: 'labs.answerReadOnly',
}

/** The professor's message to the room, while it holds (ephemeral: the lab is read again when one arrives). */
function RoomMessageBanner({ message }: { message: { text: string; until: string } }) {
  const { t } = useI18n()
  const now = useNow([message.until])
  if (Date.parse(message.until) <= now) return null
  return (
    <InfoBanner testId="student-lab-room-message" tone="info" icon="megaphone" title={t('student.lab.roomMessage')} live="status">
      <span data-testid="student-lab-room-message-content" dir="auto" className="whitespace-pre-wrap">
        {message.text}
      </span>
    </InfoBanner>
  )
}

/** A live lab's help button: ask the professor to come (about an exercise, with a note, both optional), see it taken, take it back. */
function LiveTools({ classId, lab }: { classId: string; lab: MyLab }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [asking, setAsking] = useState(false)
  const [exercise, setExercise] = useState('')
  const [note, setNote] = useState('')
  const ask = useMutation({
    mutationFn: () => askHelp(qc, classId, lab.id, { exercise_id: exercise || null, note }),
    onSuccess: () => {
      setAsking(false)
      setExercise('')
      setNote('')
    },
  })
  const withdraw = useMutation({ mutationFn: () => withdrawHelp(qc, classId, lab.id) })
  const help = lab.help ?? null
  const n = help?.exercise_id ? (lab.exercises.find((e) => e.id === help.exercise_id)?.position ?? -1) + 1 : 0
  return (
    <section data-testid="student-lab-help" aria-label={t('student.help.title')} className="flex flex-wrap items-center gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      {help ? (
        <>
          <p data-testid="student-lab-help-status" role="status" className="flex min-w-0 flex-1 basis-56 items-center gap-2 text-sm">
            <Icon testId="student-lab-help-status-icon" name="hand" className={help.state === 'taken' ? 'size-4 shrink-0 text-success-fg' : 'size-4 shrink-0 text-todo-fg'} />
            <span data-testid="student-lab-help-status-text" className="min-w-0">
              {help.state === 'taken' ? t('student.help.taken') : t('student.help.waiting')}
              {n > 0 && <span data-testid="student-lab-help-status-about" className="text-fg-muted">{` · ${t('labs.exerciseNumber', { n })}`}</span>}
            </span>
          </p>
          <Button testId="student-lab-help-withdraw" variant="secondary" loading={withdraw.isPending} onClick={() => withdraw.mutate()}>
            {t('student.help.withdraw')}
          </Button>
        </>
      ) : (
        <>
          <p data-testid="student-lab-help-hint" className="min-w-0 flex-1 basis-56 text-sm text-fg-muted">
            {t('student.help.hint')}
          </p>
          <Button testId="student-lab-help-ask" variant="secondary" onClick={() => setAsking(true)}>
            <Icon testId="student-lab-help-ask-icon" name="hand" className="size-4" />
            {t('student.help.ask')}
          </Button>
        </>
      )}
      {withdraw.isError && <FormError testId="student-lab-help-error" message={t(errorMessageKey(withdraw.error, HELP_ERRORS))} />}
      <Modal
        testId="student-lab-help-dialog"
        open={asking}
        onClose={() => {
          setAsking(false)
          ask.reset()
        }}
        title={t('student.help.title')}
        description={t('student.help.dialogHint')}
        closeLabel={t('common.close')}
        busy={ask.isPending}
        footer={
          <>
            <Button testId="student-lab-help-cancel" variant="ghost" onClick={() => setAsking(false)} disabled={ask.isPending}>
              {t('common.cancel')}
            </Button>
            <Button testId="student-lab-help-send" loading={ask.isPending} onClick={() => ask.mutate()}>
              {t('student.help.send')}
            </Button>
          </>
        }
      >
        <div data-testid="student-lab-help-form" className="flex flex-col gap-3">
          {lab.exercises.length > 0 && (
            <Select
              testId="student-lab-help-exercise"
              label={t('student.help.exercise')}
              placeholder={t('student.help.exerciseNone')}
              value={exercise}
              onChange={(e) => setExercise(e.target.value)}
              options={lab.exercises.map((e) => ({ value: e.id, label: `${t('labs.exerciseNumber', { n: e.position + 1 })} · ${e.title}` }))}
            />
          )}
          <Textarea
            testId="student-lab-help-note"
            label={t('student.help.note')}
            hint={t('student.help.noteHint')}
            dir="auto"
            rows={3}
            maxLength={HELP_NOTE_MAX}
            counter
            value={note}
            onChange={(e) => setNote(e.target.value.replace(/[\r\n]+/g, ' '))}
          />
          {ask.isError && <FormError testId="student-lab-help-send-error" message={t(errorMessageKey(ask.error, HELP_ERRORS))} />}
        </div>
      </Modal>
    </section>
  )
}

/** The professor's mark on the latest version of the answer, and their comment. */
function AnswerFeedback({ testId, feedback }: { testId: string; feedback: LabFeedback }) {
  const { t } = useI18n()
  return (
    <div data-testid={testId} role="status" className="mb-2 flex flex-col gap-1 rounded-lg bg-surface-muted px-3 py-2 text-sm">
      <p data-testid={`${testId}-head`} className="flex flex-wrap items-center gap-2">
        <span data-testid={`${testId}-label`} className="text-fg-muted">
          {t('labs.feedback.title')}
        </span>
        <Badge testId={`${testId}-badge`} tone={feedback.status === 'ok' ? 'success' : 'warning'}>
          {t(`labs.feedback.${feedback.status}`)}
        </Badge>
      </p>
      {feedback.comment !== '' && (
        <p data-testid={`${testId}-comment`} dir="auto" className="whitespace-pre-wrap">
          {feedback.comment}
        </p>
      )}
      {feedback.status === 'redo' && (
        <p data-testid={`${testId}-hint`} className="text-xs text-fg-muted">
          {t('labs.feedback.redoHint')}
        </p>
      )}
    </div>
  )
}

/** A reopen for the student (M4-T06) still running at now (this device's clock), or null (the server's word is final: a refused save refetches the lab). */
function reopenedUntil(until: string | null | undefined, now: number): string | null {
  return until && Date.parse(until) > now ? until : null
}

/** Past its due date on this device's clock (the server's word is final: a refused save refetches the lab). */
function pastDue(closesAt: string | null): boolean {
  return closesAt !== null && Date.parse(closesAt) <= Date.now()
}

/** The server keeps an answer's text without its trailing blanks. */
const trimEnd = (s: string) => s.replace(/[ \n\t]+$/, '')

const ANSWER_ERRORS: Partial<Record<string, MessageKey>> = {
  lab_closed: 'labs.answerClosed',
  class_read_only: 'labs.answerReadOnly',
  not_present: 'labs.answerNotPresent',
  invalid_answer: 'labs.answerInvalid',
  too_many_files: 'labs.answerTooManyFiles',
  invalid_file_id: 'labs.error.file',
  upload_missing: 'labs.error.file',
  upload_mismatch: 'labs.error.file',
  file_too_large: 'files.error.file_too_large',
}

/**
 * A student's answer to an exercise (M4-T02b): text and up to five files,
 * saved as a new revision; read only once the lab is closed. The form keeps
 * the revision it was edited from: when another device saved meanwhile, the
 * save is refused, the draft stays, the stored answer shows beside it, and
 * the next save replaces it.
 */
function AnswerForm({ classId, labId, live, exercise, open }: { classId: string; labId: string; live: boolean; exercise: MyLabExercise; open: boolean }) {
  const { t } = useI18n()
  const socket = useSocket()
  const fmt = useFormat()
  const qc = useQueryClient()
  const id = `student-lab-exercise-${exercise.id}-answer`
  // The stored answer this draft was edited from (not refreshed under it by
  // a refetch: another device's save shows up as a conflict instead).
  const [stored, setStored] = useState<LabAnswer | null>(exercise.answer)
  const [text, setText] = useState(stored?.text_md ?? '')
  const [files, setFiles] = useState(stored?.files ?? [])
  const [notice, setNotice] = useState<'saved' | 'changed' | null>(null)
  const [other, setOther] = useState<LabAnswer | null>(null)
  const [tooLarge, setTooLarge] = useState(false)
  const upload = useMutation({ mutationFn: (file: File) => uploadAnswerFile(file), onSuccess: (f) => setFiles((fs) => [...fs, f]) })
  const save = useMutation({
    mutationFn: () => saveAnswer(qc, classId, labId, exercise.id, { rev: stored?.rev ?? 0, text_md: text, file_ids: files.map((f) => f.id) }),
    onSuccess: (r) => {
      setStored(r.answer)
      setOther(r.ok ? null : r.answer)
      setNotice(r.ok ? 'saved' : 'changed')
    },
    onError: (err) => {
      // Closed, read only or no longer present meanwhile: the lab and class are read again, so the form gives way.
      if (isApiError(err) && (err.code === 'lab_closed' || err.code === 'class_read_only' || err.code === 'not_present')) {
        void qc.invalidateQueries({ queryKey: ['me', 'lab', classId, labId] })
        void qc.invalidateQueries({ queryKey: ['me', 'class', classId] })
      }
    },
  })
  const saved = open ? stored : exercise.answer
  const empty = trimEnd(text) === '' && files.length === 0
  const dirty = trimEnd(text) !== (stored?.text_md ?? '') || files.map((f) => f.id).join() !== (stored?.files ?? []).map((f) => f.id).join()
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && !empty && !save.isPending && !upload.isPending) save.mutate()
  }
  if (!open) {
    if (!saved) {
      return (
        <p data-testid={`${id}-none`} className="mt-3 text-sm text-fg-muted">
          {t('labs.answerNone')}
        </p>
      )
    }
    return (
      <div data-testid={id} className="mt-3 flex flex-col gap-2 rounded-lg bg-surface-muted p-3">
        <p data-testid={`${id}-meta`} className="text-xs text-fg-muted">
          {t('labs.answerSaved', { date: fmt.dateTime(saved.updated_at, 'short') })}
        </p>
        {saved.text_md !== '' && (
          <p data-testid={`${id}-text`} dir="auto" className="whitespace-pre-wrap text-sm">
            {saved.text_md}
          </p>
        )}
        {saved.files.map((f) => (
          <FileLink key={f.id} testId={`${id}-file-${f.id}`} file={f} />
        ))}
      </div>
    )
  }
  return (
    <form data-testid={id} noValidate onSubmit={submit} className="mt-3 flex flex-col gap-3 border-t border-border pt-3">
      <Textarea testId={`${id}-text`} label={t('labs.answer')} dir="auto" rows={5} maxLength={ANSWER_MAX} value={text}
        onChange={(e) => {
          setText(e.target.value)
          // A live lab's professor sees "en cours d’écriture" (ephemeral, at most every 15 s).
          if (live) sendDrafting(socket, classId, labId, exercise.id)
        }}
      />
      {files.length > 0 && (
        <ul data-testid={`${id}-files`} className="flex flex-col gap-1">
          {files.map((f) => (
            <li key={f.id} data-testid={`${id}-file-${f.id}`} className="flex items-center gap-2">
              <FileLink testId={`${id}-file-${f.id}-link`} file={f} />
              <Button testId={`${id}-file-${f.id}-remove`} variant="ghost" size="sm" onClick={() => setFiles((fs) => fs.filter((x) => x.id !== f.id))}>
                {t('labs.answerFileRemove')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {files.length < ANSWER_FILES_MAX && (
        <label data-testid={`${id}-add-field`} className="flex flex-col gap-1.5 text-sm font-medium">
          {upload.isPending ? t('items.uploading') : t('labs.answerFileAdd')}
          <input
            data-testid={`${id}-add`}
            type="file"
            disabled={upload.isPending}
            className="h-10 w-full rounded-lg border border-border-strong bg-surface px-1.5 py-1 text-sm font-normal shadow-xs file:me-3 file:h-full file:rounded-md file:border-0 file:bg-surface-muted file:px-3"
            onChange={(e) => {
              const f = e.target.files?.[0]
              e.target.value = ''
              if (!f) return
              // The server refuses more than 10 MB: said here, before the upload.
              setTooLarge(f.size > ANSWER_FILE_BYTES)
              if (f.size <= ANSWER_FILE_BYTES) upload.mutate(f)
            }}
          />
        </label>
      )}
      {tooLarge && <FormError testId={`${id}-too-large`} message={t('labs.answerFileTooLarge')} />}
      {upload.isError && <FormError testId={`${id}-upload-error`} message={t(errorMessageKey(upload.error))} />}
      {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, ANSWER_ERRORS))} />}
      {notice === 'changed' && (
        <div data-testid={`${id}-changed`} role="status" className="flex flex-col gap-2 rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          <p data-testid={`${id}-changed-note`}>{t('labs.answerChanged')}</p>
          {other && (
            <div data-testid={`${id}-stored`} className="flex flex-col gap-1 rounded-md bg-surface p-2 text-fg">
              <p data-testid={`${id}-stored-meta`} className="text-xs text-fg-muted">
                {t('labs.answerSaved', { date: fmt.dateTime(other.updated_at, 'short') })}
              </p>
              {other.text_md !== '' && (
                <p data-testid={`${id}-stored-text`} dir="auto" className="whitespace-pre-wrap">
                  {other.text_md}
                </p>
              )}
              {other.files.map((f) => (
                <FileLink key={f.id} testId={`${id}-stored-file-${f.id}`} file={f} />
              ))}
            </div>
          )}
        </div>
      )}
      <div data-testid={`${id}-actions`} className="flex flex-wrap items-center gap-3">
        <Button testId={`${id}-save`} type="submit" disabled={!dirty || empty || upload.isPending} loading={save.isPending}>
          {t('labs.answerSave')}
        </Button>
        <span data-testid={`${id}-status`} role="status" className="text-xs text-fg-muted">
          {notice === 'saved' && !dirty ? t('labs.answerSavedNow') : saved ? t('labs.answerSaved', { date: fmt.dateTime(saved.updated_at, 'short') }) : ''}
        </span>
      </div>
    </form>
  )
}
