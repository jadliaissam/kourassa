// "Partager" on the course page (M10-T04c1): the owner finds a colleague by
// e-mail address (inside the orgs they share), picks a role, and manages the
// existing shares (change the role, remove). Backend: docs/specs/courses.md,
// "Sharing with named professors".
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import {
  collaboratorsQuery,
  lookupColleague,
  SHARE_ROLES,
  shareCourse,
  unshareCourse,
  type Colleague,
  type ShareRole,
} from '../workspace/courses-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  too_many: 'share.error.tooMany',
  not_found: 'share.error.notColleague',
  invalid_email: 'share.invalidEmail',
  invalid_role: 'errors.generic',
}

const ID = 'share'

const roleOptions = (t: ReturnType<typeof useI18n>['t']) => SHARE_ROLES.map((r) => ({ value: r, label: t(`course.access.${r}`) }))

export function ShareCourseDialog({ courseId, open, onClose }: { courseId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const shares = useQuery({ ...collaboratorsQuery(courseId), enabled: open })
  const [email, setEmail] = useState('')
  // The look-up's answer: undefined before a search, null for "nobody found".
  const [found, setFound] = useState<Colleague | null | undefined>(undefined)
  const [role, setRole] = useState<ShareRole>('read')
  const list = shares.data ?? []

  const reset = () => {
    setEmail('')
    setFound(undefined)
    setRole('read')
  }
  const find = useMutation({
    mutationFn: () => lookupColleague(courseId, email.trim()),
    onSuccess: (p) => {
      setFound(p)
      // A colleague already shared with: the form edits that role.
      if (p) setRole(list.find((c) => c.professor.id === p.id)?.role ?? 'read')
    },
  })
  const add = useMutation({
    mutationFn: (p: Colleague) => shareCourse(qc, courseId, p.id, role),
    onSuccess: (_c, p) => {
      toast.push({ kind: 'success', message: t(list.some((c) => c.professor.id === p.id) ? 'share.changed' : 'share.shared', { name: p.display_name }) })
      reset()
    },
  })
  const change = useMutation({
    mutationFn: (v: { p: Colleague; role: ShareRole }) => shareCourse(qc, courseId, v.p.id, v.role),
    onSuccess: (_c, v) => toast.push({ kind: 'success', message: t('share.changed', { name: v.p.display_name }) }),
    // A stale list (another tab): show it as it is.
    onError: () => void qc.invalidateQueries({ queryKey: collaboratorsQuery(courseId).queryKey }),
  })
  const remove = useMutation({
    mutationFn: (p: Colleague) => unshareCourse(qc, courseId, p.id),
    onSuccess: (_v, p) => toast.push({ kind: 'success', message: t('share.removed', { name: p.display_name }) }),
  })

  const close = () => {
    reset()
    find.reset()
    add.reset()
    change.reset()
    remove.reset()
    onClose()
  }

  const submitFind = (e: FormEvent) => {
    e.preventDefault()
    add.reset()
    if (email.trim() && !find.isPending) find.mutate()
  }
  const busy = find.isPending || add.isPending || change.isPending || remove.isPending
  const listError = change.error ?? remove.error

  return (
    <Modal
      testId={ID}
      open={open}
      onClose={close}
      busy={busy}
      title={t('share.title')}
      closeLabel={t('common.close')}
      footer={
        <Button testId={`${ID}-done`} variant="ghost" onClick={close}>
          {t('common.close')}
        </Button>
      }
    >
      <div data-testid={`${ID}-content`} className="flex flex-col gap-5">
        <form data-testid={`${ID}-find-form`} onSubmit={submitFind} className="flex flex-col gap-3">
          <p data-testid={`${ID}-hint`} className="text-sm text-fg-muted">
            {t('share.hint')}
          </p>
          <div data-testid={`${ID}-find-row`} className="flex flex-wrap items-end gap-2">
            <div data-testid={`${ID}-find-field`} className="min-w-48 flex-1">
              <Input
                testId={`${ID}-email`}
                label={t('share.email')}
                type="email"
                inputMode="email"
                autoComplete="off"
                dir="ltr"
                required
                maxLength={254}
                value={email}
                onChange={(e) => {
                  setEmail(e.target.value)
                  setFound(undefined)
                }}
              />
            </div>
            <Button testId={`${ID}-find`} type="submit" variant="secondary" loading={find.isPending} disabled={!email.trim()}>
              {t('share.find')}
            </Button>
          </div>
          {find.isError && <FormError testId={`${ID}-find-error`} message={t(errorMessageKey(find.error, ERRORS))} />}
          {found === null && (
            <p data-testid={`${ID}-not-found`} role="status" className="text-sm text-fg-muted">
              {t('share.notFound')}
            </p>
          )}
        </form>

        {found && (
          <div data-testid={`${ID}-found`} className="flex flex-col gap-3 rounded-xl border border-border bg-canvas p-3">
            <p data-testid={`${ID}-found-name`} dir="auto" className="text-sm">
              <span data-testid={`${ID}-found-display`} className="font-medium">
                {found.display_name}
              </span>{' '}
              <span data-testid={`${ID}-found-email`} dir="ltr" className="text-fg-muted">
                {found.email}
              </span>
            </p>
            <Select
              testId={`${ID}-role`}
              label={t('share.role')}
              hint={t(`share.role.${role}.hint`)}
              value={role}
              onChange={(e) => setRole(e.target.value as ShareRole)}
              options={roleOptions(t)}
            />
            {add.isError && <FormError testId={`${ID}-add-error`} message={t(errorMessageKey(add.error, ERRORS))} />}
            <div data-testid={`${ID}-add-actions`} className="flex justify-end">
              <Button testId={`${ID}-add`} loading={add.isPending} onClick={() => add.mutate(found)}>
                <Icon testId={`${ID}-add-icon`} name="userPlus" className="size-4" />
                {t('share.add', { name: found.display_name })}
              </Button>
            </div>
          </div>
        )}

        <section data-testid={`${ID}-list-section`} aria-labelledby={`${ID}-list-title`} className="flex flex-col gap-2">
          <h3 data-testid={`${ID}-list-title`} id={`${ID}-list-title`} className="text-sm font-semibold">
            {t('share.listTitle')}
          </h3>
          {shares.isPending ? (
            <SkeletonText testId={`${ID}-loading`} lines={2} />
          ) : shares.isError ? (
            <FormError testId={`${ID}-error`} message={t(errorMessageKey(shares.error))} />
          ) : list.length === 0 ? (
            <p data-testid={`${ID}-empty`} className="text-sm text-fg-muted">
              {t('share.listEmpty')}
            </p>
          ) : (
            <ul data-testid={`${ID}-list`} className="flex flex-col gap-2">
              {list.map((c) => (
                <li key={c.professor.id} data-testid={`${ID}-row-${c.professor.id}`} className="flex flex-wrap items-center gap-2 rounded-xl border border-border p-3">
                  <div data-testid={`${ID}-row-${c.professor.id}-who`} className="min-w-0 flex-1">
                    <p data-testid={`${ID}-row-${c.professor.id}-name`} dir="auto" className="truncate text-sm font-medium">
                      {c.professor.display_name}
                    </p>
                    <p data-testid={`${ID}-row-${c.professor.id}-email`} dir="ltr" className="truncate text-start text-xs text-fg-muted">
                      {c.professor.email}
                    </p>
                    {!c.active && (
                      <p data-testid={`${ID}-row-${c.professor.id}-inactive`} className="mt-1 flex flex-wrap items-center gap-2 text-xs text-fg-muted">
                        <Badge testId={`${ID}-row-${c.professor.id}-inactive-badge`} tone="warning">
                          {t('share.inactive')}
                        </Badge>
                        {t('share.inactiveHint')}
                      </p>
                    )}
                  </div>
                  <select
                    data-testid={`${ID}-row-${c.professor.id}-role`}
                    aria-label={t('share.roleOf', { name: c.professor.display_name })}
                    value={c.role}
                    disabled={busy}
                    onChange={(e) => change.mutate({ p: c.professor, role: e.target.value as ShareRole })}
                    className="min-h-10 rounded-lg border border-border-strong bg-surface px-2 text-sm text-fg disabled:cursor-not-allowed disabled:opacity-50 max-sm:min-h-12 max-sm:text-base"
                  >
                    {roleOptions(t).map((o) => (
                      <option key={o.value} data-testid={`${ID}-row-${c.professor.id}-role-option-${o.value}`} value={o.value}>
                        {o.label}
                      </option>
                    ))}
                  </select>
                  <Button
                    testId={`${ID}-row-${c.professor.id}-remove`}
                    variant="ghost"
                    size="icon"
                    disabled={busy}
                    aria-label={t('share.remove', { name: c.professor.display_name })}
                    onClick={() => remove.mutate(c.professor)}
                  >
                    <Icon testId={`${ID}-row-${c.professor.id}-remove-icon`} name="trash" className="size-4" />
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {listError && <FormError testId={`${ID}-list-error`} message={t(errorMessageKey(listError, ERRORS))} />}
        </section>
      </div>
    </Modal>
  )
}
