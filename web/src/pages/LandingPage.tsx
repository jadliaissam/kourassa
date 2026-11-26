// The landing page (M1-T25): what Kourassa is, for professors and for
// students, with their own calls to action, and the contact form
// (POST /public/contact, to the platform admins). Signed-in visitors never
// see it: / sends them home. Spec: docs/specs/landing.md.
import { useMutation } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { api } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { Preferences } from '../app/Preferences'
import { STUDENT_DATA_ACTIONS } from '../app/student-data-actions'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { buttonClasses } from '../ui/button-styles'
import { Button } from '../ui/Button'
import { Icon, type IconName } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'

type Role = 'professor' | 'student' | 'other'

const PROFESSOR_FEATURES: { id: string; icon: IconName }[] = [
  { id: 'classes', icon: 'classes' },
  { id: 'qr', icon: 'scan' },
  { id: 'attendance', icon: 'calendar' },
  { id: 'soon', icon: 'grades' },
]
const STUDENT_FEATURES: { id: string; icon: IconName }[] = [
  { id: 'join', icon: 'plus' },
  { id: 'checkin', icon: 'scan' },
  { id: 'history', icon: 'check' },
  ...(STUDENT_DATA_ACTIONS ? [{ id: 'data', icon: 'me' } as const] : []),
]

export function LandingPage() {
  const { t } = useI18n()
  const [role, setRole] = useState<Role>('professor')
  const askAccess = () => {
    setRole('professor')
    // A smooth scroll is motion: an instant jump under reduced motion (ui-behaviors/motion).
    const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
    document.getElementById('contact')?.scrollIntoView?.({ behavior: reduce ? 'auto' : 'smooth' })
    document.querySelector<HTMLInputElement>('[data-testid="landing-contact-name"]')?.focus({ preventScroll: true })
  }
  return (
    <div data-testid="landing" className="relative isolate min-h-dvh overflow-hidden bg-canvas text-fg">
      <div data-testid="landing-glow" aria-hidden="true" className="pointer-events-none absolute -top-32 start-1/2 -z-10 size-[36rem] -translate-x-1/2 rounded-full bg-brand/15 blur-3xl rtl:translate-x-1/2" />
      <header data-testid="landing-header" className="mx-auto flex w-full max-w-6xl items-center justify-between gap-4 px-4 py-4 sm:px-6">
        <span data-testid="landing-brand" className="text-xl font-semibold tracking-tight text-accent">
          Kourassa <span data-testid="landing-brand-ar" lang="ar" dir="rtl" className="font-normal tracking-normal">· كراسة</span>
        </span>
        <nav data-testid="landing-nav" aria-label={t('landing.nav')} className="flex items-center gap-2">
          <Preferences testId="landing-preferences" />
          <Link data-testid="landing-login" to="/login" className={buttonClasses('secondary', 'sm')}>
            {t('landing.login')}
          </Link>
        </nav>
      </header>

      <main data-testid="landing-main" className="mx-auto flex w-full max-w-6xl flex-col gap-20 px-4 pt-10 pb-20 sm:px-6 sm:pt-16">
        <section data-testid="landing-hero" aria-labelledby="landing-title" className="flex animate-fade-in flex-col items-center gap-5 text-center motion-reduce:animate-none">
          <h1 data-testid="landing-title" id="landing-title" className="max-w-3xl text-3xl font-semibold tracking-tight text-balance sm:text-5xl">
            {t('landing.title')}
          </h1>
          <p data-testid="landing-lead" className="max-w-2xl text-lg text-fg-muted text-balance">
            {t('landing.lead')}
          </p>
          <div data-testid="landing-hero-actions" className="flex flex-wrap justify-center gap-3">
            <a data-testid="landing-hero-professors" href="#professors" className={buttonClasses('primary', 'md')}>
              {t('landing.forProfessors')}
            </a>
            <a data-testid="landing-hero-students" href="#students" className={buttonClasses('secondary', 'md')}>
              {t('landing.forStudents')}
            </a>
          </div>
        </section>

        <Audience
          id="professors"
          features={PROFESSOR_FEATURES}
          actions={
            <>
              <Button testId="landing-professors-ask" onClick={askAccess}>
                {t('landing.professors.ask')}
              </Button>
              <Link data-testid="landing-professors-login" to="/login" className={buttonClasses('ghost', 'md')}>
                {t('landing.login')}
              </Link>
            </>
          }
        />
        <Audience
          id="students"
          features={STUDENT_FEATURES}
          actions={
            <>
              <Link data-testid="landing-students-join" to="/join" search={{}} className={buttonClasses('primary', 'md')}>
                {t('landing.students.join')}
              </Link>
              <Link data-testid="landing-students-login" to="/login" className={buttonClasses('ghost', 'md')}>
                {t('landing.login')}
              </Link>
            </>
          }
        />

        <ContactForm role={role} onRole={setRole} />
      </main>

      <footer data-testid="landing-footer" className="border-t border-border py-6 text-center text-sm text-fg-muted">
        {t('landing.footer')}
      </footer>
    </div>
  )
}

function Audience({ id, features, actions }: { id: 'professors' | 'students'; features: { id: string; icon: IconName }[]; actions: React.ReactNode }) {
  const { t } = useI18n()
  const k = (s: string) => `landing.${id}.${s}` as MessageKey
  return (
    <section data-testid={`landing-${id}`} id={id} aria-labelledby={`landing-${id}-title`} className="flex scroll-mt-6 flex-col gap-6">
      <div data-testid={`landing-${id}-heading`} className="flex flex-col gap-2">
        <h2 data-testid={`landing-${id}-title`} id={`landing-${id}-title`} className="text-2xl font-semibold tracking-tight">
          {t(k('title'))}
        </h2>
        <p data-testid={`landing-${id}-lead`} className="max-w-2xl text-fg-muted">
          {t(k('lead'))}
        </p>
      </div>
      <ul data-testid={`landing-${id}-features`} className={`grid gap-4 ${features.length === 3 ? 'sm:grid-cols-3' : 'sm:grid-cols-2 xl:grid-cols-4'}`}>
        {features.map((f) => (
          <li
            key={f.id}
            data-testid={`landing-${id}-feature-${f.id}`}
            className="flex flex-col gap-2 rounded-2xl border border-border bg-surface p-5 shadow-sm transition-shadow duration-200 hover:shadow-md motion-reduce:transition-none"
          >
            <span data-testid={`landing-${id}-feature-${f.id}-icon`} className="inline-flex size-10 items-center justify-center rounded-xl bg-brand-subtle text-accent">
              <Icon testId={`landing-${id}-feature-${f.id}-svg`} name={f.icon} className="size-5" />
            </span>
            <h3 data-testid={`landing-${id}-feature-${f.id}-title`} className="font-semibold">
              {t(k(`${f.id}.title`))}
            </h3>
            <p data-testid={`landing-${id}-feature-${f.id}-text`} className="text-sm text-fg-muted">
              {t(k(`${f.id}.text`))}
            </p>
          </li>
        ))}
      </ul>
      <div data-testid={`landing-${id}-actions`} className="flex flex-wrap gap-3">
        {actions}
      </div>
    </section>
  )
}

const FIELD_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_name: 'landing.contact.error.name',
  invalid_email: 'landing.contact.error.email',
  invalid_message: 'landing.contact.error.message',
  invalid_role: 'errors.generic',
  contact_daily_limit: 'landing.contact.error.daily',
}

function ContactForm({ role, onRole }: { role: Role; onRole: (r: Role) => void }) {
  const { t } = useI18n()
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [message, setMessage] = useState('')
  // The honeypot: hidden from people (and screen readers); a robot fills it.
  const [website, setWebsite] = useState('')
  const send = useMutation({
    mutationFn: () => api.post<undefined>('/public/contact', { name, email, role, message, website }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!send.isPending) send.mutate()
  }
  return (
    <section data-testid="landing-contact" id="contact" aria-labelledby="landing-contact-title" className="flex scroll-mt-6 flex-col gap-6">
      <div data-testid="landing-contact-heading" className="flex flex-col gap-2">
        <h2 data-testid="landing-contact-title" id="landing-contact-title" className="text-2xl font-semibold tracking-tight">
          {t('landing.contact.title')}
        </h2>
        <p data-testid="landing-contact-lead" className="max-w-2xl text-fg-muted">
          {t('landing.contact.lead')}
        </p>
      </div>
      {send.isSuccess ? (
        <p data-testid="landing-contact-sent" role="status" className="animate-step-in rounded-2xl bg-success-subtle p-5 text-success-fg motion-reduce:animate-none">
          {t('landing.contact.sent')}
        </p>
      ) : (
        <form data-testid="landing-contact-form" onSubmit={submit} className="grid max-w-2xl gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:grid-cols-2 sm:p-6">
          <Input testId="landing-contact-name" label={t('landing.contact.name')} autoComplete="name" maxLength={200} required value={name} onChange={(e) => setName(e.target.value)} />
          <Input testId="landing-contact-email" label={t('landing.contact.email')} type="email" autoComplete="email" dir="ltr" maxLength={254} required value={email} onChange={(e) => setEmail(e.target.value)} />
          <div data-testid="landing-contact-role-cell" className="sm:col-span-2">
            <Select
              testId="landing-contact-role"
              label={t('landing.contact.role')}
              value={role}
              onChange={(e) => onRole(e.target.value as Role)}
              options={[
                { value: 'professor', label: t('landing.contact.role.professor') },
                { value: 'student', label: t('landing.contact.role.student') },
                { value: 'other', label: t('landing.contact.role.other') },
              ]}
            />
          </div>
          <div data-testid="landing-contact-message-cell" className="sm:col-span-2">
            <Textarea testId="landing-contact-message" label={t('landing.contact.message')} rows={5} maxLength={2000} required value={message} onChange={(e) => setMessage(e.target.value)} />
          </div>
          <div data-testid="landing-contact-hp" aria-hidden="true" className="sr-only">
            <label data-testid="landing-contact-hp-label">
              Website
              <input data-testid="landing-contact-hp-input" type="text" name="website" tabIndex={-1} autoComplete="off" value={website} onChange={(e) => setWebsite(e.target.value)} />
            </label>
          </div>
          {send.isError && (
            <div data-testid="landing-contact-error-cell" className="sm:col-span-2">
              <FormError testId="landing-contact-error" message={t(errorMessageKey(send.error, FIELD_ERRORS))} />
            </div>
          )}
          <div data-testid="landing-contact-actions" className="flex justify-end sm:col-span-2">
            <Button testId="landing-contact-submit" type="submit" loading={send.isPending}>
              {t('landing.contact.submit')}
            </Button>
          </div>
        </form>
      )}
    </section>
  )
}
