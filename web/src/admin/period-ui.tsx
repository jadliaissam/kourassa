import { Link, type LinkProps } from '@tanstack/react-router'
import { useRef, type ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import type { Period, PeriodField } from './years-api'

interface PeriodFieldsProps {
  /** Prefix: the wrapper is `-fields`, the inputs `-label`, `-starts`, `-ends` (a dialog may share the prefix). */
  testId: string
  value: Period
  onChange: (p: Period) => void
  labelHint: string
  error: { field: PeriodField | null; message: string } | null
}

/** Label plus inclusive start and end dates (native date inputs, YYYY-MM-DD). */
export function PeriodFields({ testId, value, onChange, labelHint, error }: PeriodFieldsProps) {
  const { t } = useI18n()
  return (
    <div data-testid={`${testId}-fields`} className="grid gap-4 sm:grid-cols-2">
      <div data-testid={`${testId}-label-wrap`} className="sm:col-span-2">
        <Input
          testId={`${testId}-label`}
          label={t('period.label')}
          hint={labelHint}
          required
          maxLength={100}
          value={value.label}
          error={error?.field === 'label' ? error.message : undefined}
          onChange={(e) => onChange({ ...value, label: e.target.value })}
        />
      </div>
      <Input
        testId={`${testId}-starts`}
        label={t('period.starts')}
        type="date"
        required
        dir="ltr"
        value={value.starts_on}
        max={value.ends_on || undefined}
        onChange={(e) => onChange({ ...value, starts_on: e.target.value })}
      />
      <Input
        testId={`${testId}-ends`}
        label={t('period.ends')}
        type="date"
        required
        dir="ltr"
        value={value.ends_on}
        min={value.starts_on || undefined}
        error={error?.field === 'dates' ? error.message : undefined}
        onChange={(e) => onChange({ ...value, ends_on: e.target.value })}
      />
    </div>
  )
}

/** "1 sept. 2025 – 31 août 2026", in the org's calendar (bare dates are not shifted). */
export function PeriodText({ testId, starts, ends }: { testId: string; starts: string; ends: string }) {
  const fmt = useFormat()
  return (
    <span data-testid={testId} className="whitespace-nowrap tabular-nums">
      {fmt.date(starts, 'medium')} – {fmt.date(ends, 'medium')}
    </span>
  )
}

/** A form-level error (not tied to one field), shaken in on every failure. */
export function FormError({ testId, message }: { testId: string; message: string }) {
  return (
    <p data-testid={testId} role="alert" className="animate-shake rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none">
      {message}
    </p>
  )
}

interface ConfirmModalProps {
  testId: string
  open: boolean
  title: string
  body: string
  confirmLabel: string
  pending: boolean
  /** The action cannot succeed now (the message says why). */
  disabled?: boolean
  /** Why the last attempt failed, shown under the message. */
  error?: string
  onConfirm: () => void
  onClose: () => void
}

/** A destructive action's confirmation; parts `-cancel`, `-submit`, `-message`. */
export function ConfirmModal({ testId, open, title, body, confirmLabel, pending, disabled, error, onConfirm, onClose }: ConfirmModalProps) {
  const { t } = useI18n()
  // The safe choice takes the focus (ui-components/dialog): Enter on open does not destroy.
  const cancel = useRef<HTMLButtonElement>(null)
  return (
    <Modal
      testId={testId}
      open={open}
      onClose={onClose}
      initialFocus={cancel}
      title={title}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button ref={cancel} testId={`${testId}-cancel`} variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${testId}-submit`} variant="danger" disabled={disabled} loading={pending} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <p data-testid={`${testId}-message`} className="text-sm text-fg-muted">
        {body}
      </p>
      {error && <FormError testId={`${testId}-error`} message={error} />}
    </Modal>
  )
}

/** "← Back to …" above a page header (the arrow mirrors in RTL). */
export function BackLink({ testId, children, ...link }: LinkProps & { testId: string; children: ReactNode }) {
  return (
    <Link
      {...link}
      data-testid={testId}
      className="mb-4 inline-flex items-center gap-1.5 text-sm text-fg-muted transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
    >
      <Icon testId={`${testId}-icon`} name="arrowBack" className="size-4 rtl:-scale-x-100" />
      {children}
    </Link>
  )
}
