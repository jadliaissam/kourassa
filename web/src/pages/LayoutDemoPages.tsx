// Dev-only demos of the layouts (routes /dev/auth, /dev/shell, /dev/app-shell, /dev/student-shell).
import { AppShell, type NavItem } from '../layouts/AppShell'
import { AuthLayout } from '../layouts/AuthLayout'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { ThemeToggle } from '../ui/ThemeToggle'

const THEME_LABELS = { group: 'Theme', light: 'Light', dark: 'Dark', system: 'System' }
const SHELL_LABELS = { nav: 'Main', skip: 'Skip to content' }

const PROFESSOR_NAV: NavItem[] = [
  { id: 'classes', label: 'Classes', href: '/dev/app-shell', icon: 'classes' },
  { id: 'grades', label: 'Grades', href: '/dev/app-shell#grades', icon: 'grades' },
  { id: 'me', label: 'Account', href: '/dev/app-shell#me', icon: 'me' },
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
      <form data-testid="demo-auth-form" onSubmit={(e) => e.preventDefault()} className="flex flex-col gap-4">
        <Input testId="demo-auth-email" label="Email" type="email" autoComplete="username" />
        <Input testId="demo-auth-password" label="Password" type="password" autoComplete="current-password" />
        <Button testId="demo-auth-submit" type="submit">
          Sign in
        </Button>
      </form>
    </AuthLayout>
  )
}

/** The shell with a professor's entries: the header, the icon rail (the bottom nav on phones). */
export function AppShellDemoPage() {
  return (
    <AppShell
      testId="demo-shell"
      brand="Kourassa"
      brandMark="K"
      nav={PROFESSOR_NAV}
      activeId="classes"
      labels={SHELL_LABELS}
      headerActions={<ThemeToggle testId="demo-shell-theme" labels={THEME_LABELS} />}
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

/** The same shell with a student's entries. */
export function StudentShellDemoPage() {
  return (
    <AppShell testId="demo-student" brand="Kourassa"
      brandMark="K" nav={STUDENT_NAV} activeId="classes" labels={SHELL_LABELS}>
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
