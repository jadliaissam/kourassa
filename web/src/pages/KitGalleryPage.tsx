// Dev-only gallery of the ui/ kit (route /dev/kit, registered only when
// import.meta.env.DEV). Strings are placeholders; the real app translates them.
import { useState, type ReactNode } from 'react'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Drawer } from '../ui/Drawer'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { PasswordInput } from '../ui/PasswordInput'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { Skeleton, SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { Tabs } from '../ui/Tabs'
import { ThemeToggle } from '../ui/ThemeToggle'
import { ToastProvider } from '../ui/ToastProvider'
import { useToast } from '../ui/toast-context'
import { KitTokens } from './KitTokens'

const THEME_LABELS = { group: 'Theme', light: 'Light', dark: 'Dark', system: 'System' }

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section data-testid={`kit-section-${id}`} className="flex flex-col gap-3">
      <h2 data-testid={`kit-section-${id}-title`} className="text-lg font-semibold">
        {title}
      </h2>
      <div data-testid={`kit-section-${id}-body`} className="flex flex-wrap items-start gap-3">
        {children}
      </div>
    </section>
  )
}

const ROWS = [
  { id: 'a1', name: 'Amina Benali', status: 'present' },
  { id: 'b2', name: 'Youssef El Idrissi', status: 'late' },
  { id: 'c3', name: 'Salma Tazi', status: 'absent' },
]

function ToastButtons() {
  const toast = useToast()
  return (
    <>
      <Button testId="kit-toast-info" variant="secondary" onClick={() => toast.push({ message: 'Saved.' })}>
        Info toast
      </Button>
      <Button
        testId="kit-toast-error"
        variant="secondary"
        onClick={() => toast.push({ kind: 'error', message: 'Could not save. Try again.' })}
      >
        Error toast
      </Button>
    </>
  )
}

export function KitGalleryPage() {
  const [modal, setModal] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [tab, setTab] = useState('one')

  return (
    <ToastProvider testId="kit-toasts" dismissLabel="Dismiss" regionLabel="Notifications">
      <div data-testid="kit-gallery" className="flex w-full flex-col gap-8 bg-canvas p-4 pb-16 text-fg lg:p-8">
        <PageHeader
          testId="kit-header"
          title="UI kit"
          description="Dev-only gallery. Toggle the theme and the page direction to review each component."
          actions={<ThemeToggle testId="kit-theme" labels={THEME_LABELS} />}
        />

        <Section id="tokens" title="Tokens (both themes)">
          <KitTokens />
        </Section>

        <Section id="buttons" title="Buttons">
          <Button testId="kit-button-primary">Primary</Button>
          <Button testId="kit-button-secondary" variant="secondary">
            Secondary
          </Button>
          <Button testId="kit-button-ghost" variant="ghost">
            Ghost
          </Button>
          <Button testId="kit-button-danger" variant="danger">
            Danger
          </Button>
          <Button testId="kit-button-small" size="sm">
            Small
          </Button>
          <Button testId="kit-button-loading" loading>
            Loading
          </Button>
          <Button testId="kit-button-disabled" disabled>
            Disabled
          </Button>
        </Section>

        <Section id="fields" title="Fields">
          <div data-testid="kit-fields-grid" className="grid w-full gap-4 sm:grid-cols-2">
            <Input testId="kit-input" label="Email" type="email" placeholder="name@example.com" hint="We never share it." />
            <PasswordInput testId="kit-input-error" label="Password" autoComplete="new-password" error="At least 10 characters." />
            <Select
              testId="kit-select"
              label="Language"
              options={[
                { value: 'fr', label: 'Français' },
                { value: 'ar', label: 'العربية' },
              ]}
              placeholder="Choose…"
            />
            <Checkbox testId="kit-checkbox" label="Remember this device" hint="Not on shared computers." />
          </div>
        </Section>

        <Section id="badges" title="Badges">
          <Badge testId="kit-badge-neutral">Neutral</Badge>
          <Badge testId="kit-badge-brand" tone="brand">
            Brand
          </Badge>
          <Badge testId="kit-badge-success" tone="success">
            Present
          </Badge>
          <Badge testId="kit-badge-warning" tone="warning">
            Late
          </Badge>
          <Badge testId="kit-badge-danger" tone="danger">
            Absent
          </Badge>
        </Section>

        <Section id="overlays" title="Modal, drawer, toast">
          <Button testId="kit-open-modal" variant="secondary" onClick={() => setModal(true)}>
            Open modal
          </Button>
          <Button testId="kit-open-drawer" variant="secondary" onClick={() => setDrawer(true)}>
            Open drawer
          </Button>
          <ToastButtons />
          <Modal
            testId="kit-modal"
            open={modal}
            onClose={() => setModal(false)}
            title="Archive this class?"
            closeLabel="Close"
            footer={
              <>
                <Button testId="kit-modal-cancel" variant="ghost" onClick={() => setModal(false)}>
                  Cancel
                </Button>
                <Button testId="kit-modal-confirm" variant="danger" onClick={() => setModal(false)}>
                  Archive
                </Button>
              </>
            }
          >
            <p data-testid="kit-modal-text" className="text-sm text-fg-muted">
              Students keep read access; check-in closes.
            </p>
          </Modal>
          <Drawer testId="kit-drawer" open={drawer} onClose={() => setDrawer(false)} title="Details" closeLabel="Close">
            <p data-testid="kit-drawer-text" className="text-sm text-fg-muted">
              Side panel content.
            </p>
          </Drawer>
        </Section>

        <Section id="tabs" title="Tabs">
          <div data-testid="kit-tabs-wrap" className="w-full">
            <Tabs
              testId="kit-tabs"
              label="Example tabs"
              value={tab}
              onChange={setTab}
              tabs={[
                { id: 'one', label: 'Students', content: <p data-testid="kit-tabs-one-text">First panel.</p> },
                { id: 'two', label: 'Attendance', content: <p data-testid="kit-tabs-two-text">Second panel.</p> },
                { id: 'three', label: 'Grades', content: <p data-testid="kit-tabs-three-text">Third panel.</p> },
              ]}
            />
          </div>
        </Section>

        <Section id="table" title="Table">
          <div data-testid="kit-table-wrap" className="w-full">
            <Table
              testId="kit-table"
              caption="Attendance"
              rows={ROWS}
              rowKey={(r) => r.id}
              columns={[
                { key: 'name', header: 'Student', cell: (r) => r.name },
                {
                  key: 'status',
                  header: 'Status',
                  align: 'end',
                  cell: (r) => (
                    <Badge
                      testId={`kit-table-badge-${r.id}`}
                      tone={r.status === 'present' ? 'success' : r.status === 'late' ? 'warning' : 'danger'}
                    >
                      {r.status}
                    </Badge>
                  ),
                },
              ]}
            />
          </div>
        </Section>

        <Section id="states" title="Empty and loading states">
          <div data-testid="kit-empty-wrap" className="w-full rounded-lg border border-border bg-surface">
            <EmptyState
              testId="kit-empty"
              title="No classes yet"
              description="Create your first class to start taking attendance."
              action={<Button testId="kit-empty-cta">Create a class</Button>}
            />
          </div>
          <div data-testid="kit-skeleton-wrap" className="flex w-full flex-col gap-3 rounded-lg border border-border bg-surface p-4">
            <Skeleton testId="kit-skeleton" className="h-6 w-40" />
            <SkeletonText testId="kit-skeleton-text" />
          </div>
        </Section>
      </div>
    </ToastProvider>
  )
}
