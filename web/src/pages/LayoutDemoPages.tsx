// Dev-only demos of the layouts (routes /dev/auth, /dev/shell, /dev/student-shell).
import { AppShell, type NavItem } from '../layouts/AppShell'
import { AuthLayout } from '../layouts/AuthLayout'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { ThemeToggle } from '../ui/ThemeToggle'

const THEME_LABELS = { group: 'Theme', light: 'Light', dark: 'Dark', system: 'System' }
const SHELL_LABELS = { nav: 'Main', menu: 'Menu', close: 'Close' }

const PROFESSOR_NAV: NavItem[] = [
  { id: 'classes', label: 'Classes', href: '/dev/shell', icon: 'classes' },
  { id: 'grades', label: 'Grades', href: '/dev/shell#grades', icon: 'grades' },
  { id: 'me', label: 'Account', href: '/dev/shell#me', icon: 'me' },
]

const STUDENT_NAV: NavItem[] = [
  { id: 'classes', label: 'Classes', href: '/dev/student-shell', icon: 'classes' },
  { id: 'grades', label: 'Grades', href: '/dev/student-shell#grades', icon: 'grades' },
  { id: 'me', label: 'Me', href: '/dev/student-shell#me', icon: 'me' },
]

export function AuthDemoPage() {
  return (
    <AuthLayout
      testId="demo-auth"
      title="Sign in"
      subtitle="Use your Kourassa account."
      footer={<ThemeToggle testId="demo-auth-theme" labels={THEME_LABELS} />}
    >
      <Input testId="demo-auth-email" label="Email" type="email" />
      <Input testId="demo-auth-password" label="Password" type="password" />
      <Button testId="demo-auth-submit">Sign in</Button>
    </AuthLayout>
  )
}

export function ProfessorShellDemoPage() {
  return (
    <AppShell
      testId="demo-shell"
      variant="sidebar"
      brand="Kourassa"
      nav={PROFESSOR_NAV}
      activeId="classes"
      labels={SHELL_LABELS}
      sidebarFooter={<ThemeToggle testId="demo-shell-theme" labels={THEME_LABELS} />}
    >
      <PageHeader
        testId="demo-shell-header"
        title="Classes"
        description="Your classes this semester."
        actions={<Button testId="demo-shell-create">New class</Button>}
      />
      <div data-testid="demo-shell-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="demo-shell-empty" title="No classes yet" description="Create a class to get started." />
      </div>
    </AppShell>
  )
}

export function StudentShellDemoPage() {
  return (
    <AppShell testId="demo-student" variant="tabbar" brand="Kourassa" nav={STUDENT_NAV} activeId="classes" labels={SHELL_LABELS}>
      <PageHeader
        testId="demo-student-header"
        title="Classes"
        actions={<ThemeToggle testId="demo-student-theme" labels={THEME_LABELS} />}
      />
      <div data-testid="demo-student-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="demo-student-empty" title="No classes yet" description="Join a class with the code from your professor." />
      </div>
    </AppShell>
  )
}
