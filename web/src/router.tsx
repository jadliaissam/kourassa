import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRootRouteWithContext,
  createRoute,
  createRouter,
  lazyRouteComponent,
  notFound,
  redirect,
  type ParsedLocation,
  type RouterHistory,
} from '@tanstack/react-router'
import { api, isApiError, isUnauthenticated } from './api/client'
import { myOrgsQuery, switchOrg } from './workspace/workspace-api'
import { forgetSession, homePath, meQuery, safeReturnTo, type Account, type AccountKind } from './auth/session'
import type { InviteFilter } from './admin/invites-api'
import type { OrgStatus } from './admin/orgs-api'
import type { ProfessorFilter } from './admin/professors-api'
import { MCP_TABS, type McpTab } from './admin/mcp-tabs'
import type { QuestionKind } from './workspace/questions-api'
import { PROJECT_KINDS, PROJECT_TABS, projectSearchTerm, type ProjectKind, type ProjectListState, type ProjectTab } from './workspace/projects-api'
import { PHD_STATES, type PhdState } from './workspace/phd-api'
import { parseMonth } from './app/calendar-api'
import { studentClassTabParam, type StudentClassTab } from './pages/student-class-tabs'
import { RootLayout } from './app/ImpersonationBanner'
import { AdminHomePage } from './pages/AdminHomePage'
import { ErrorPage, NotFoundPage } from './pages/ErrorPages'
import { HomePage } from './pages/HomePage'
import { LandingPage } from './pages/LandingPage'
import { LoginPage } from './pages/LoginPage'
import { SocketClient, type SocketClientOptions } from './realtime/socket'

export interface RouterContext {
  queryClient: QueryClient
}

/** Signed-in account of one of `kinds`; otherwise redirects to login (keeping `returnTo`) or to the account's own home. */
async function requireAccount(queryClient: QueryClient, location: ParsedLocation, kinds: AccountKind[]): Promise<Account> {
  const me = await queryClient.ensureQueryData(meQuery)
  if (!me) throw redirect({ to: '/login', search: { returnTo: location.href } })
  if (!kinds.includes(me.kind)) throw redirect({ to: homePath(me.kind) })
  return me
}

const rootRoute = createRootRouteWithContext<RouterContext>()({
  component: RootLayout,
  notFoundComponent: NotFoundPage,
  errorComponent: ErrorPage,
})

// The landing page for visitors (M1-T25); a signed-in account goes home.
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  beforeLoad: async ({ context }) => {
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (me) throw redirect({ to: homePath(me.kind) })
  },
  component: LandingPage,
})

export interface LoginSearch {
  returnTo?: string
  /** Set when a 401 ended the session mid-use: the page says so. */
  expired?: true
  /** Set after a password reset: the page says the new password works. */
  reset?: true
}

export const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (search: Record<string, unknown>): LoginSearch => {
    // Every key is returned, even when undefined: the router merges this over
    // the raw query, so an omitted key would keep its unchecked value.
    return {
      returnTo: safeReturnTo(search.returnTo),
      expired: search.expired === true ? true : undefined,
      reset: search.reset === true ? true : undefined,
    }
  },
  beforeLoad: async ({ context, search }) => {
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (me) throw redirect({ href: safeReturnTo(search.returnTo) ?? homePath(me.kind) })
  },
  component: LoginPage,
})

// The admin console: one guard for every page under /admin.
const adminRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['platform_admin']),
  }),
})

const adminHomeRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/',
  component: AdminHomePage,
})

const ORG_STATUSES: OrgStatus[] = ['active', 'archived', 'all']

const adminOrgsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'orgs',
})

const adminOrgsListRoute = createRoute({
  getParentRoute: () => adminOrgsRoute,
  path: '/',
  // Every key is returned (see the login route): the router merges this over the raw query.
  validateSearch: (search: Record<string, unknown>): { status?: OrgStatus } => ({
    status: ORG_STATUSES.includes(search.status as OrgStatus) ? (search.status as OrgStatus) : undefined,
  }),
  // Admin screens are lazy chunks, prefetched on intent (ROADMAP 2.7).
  component: lazyRouteComponent(() => import('./pages/OrgsPage'), 'OrgsPage'),
})

const adminOrgRoute = createRoute({
  getParentRoute: () => adminOrgsRoute,
  path: '$orgId',
  component: lazyRouteComponent(() => import('./pages/OrgPage'), 'OrgPage'),
})

const adminStudentMergeRoute = createRoute({
  getParentRoute: () => adminOrgsRoute,
  path: '$orgId/student-merge',
  component: lazyRouteComponent(() => import('./pages/StudentMergePage'), 'StudentMergePage'),
})

const adminStudentLoginsRoute = createRoute({
  getParentRoute: () => adminOrgsRoute,
  path: '$orgId/student-logins',
  component: lazyRouteComponent(() => import('./pages/StudentLoginsPage'), 'StudentLoginsPage'),
})

const adminInvitesRoute = createRoute({
  getParentRoute: () => adminOrgsRoute,
  path: '$orgId/invites',
  // Every key is returned (see the login route): the router merges this over the raw query.
  validateSearch: (search: Record<string, unknown>): { status?: InviteFilter } => ({
    status: search.status === 'open' || search.status === 'all' ? search.status : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/InvitesPage'), 'InvitesPage'),
})

const PROFESSOR_FILTERS: ProfessorFilter[] = ['all', 'active', 'disabled']

const adminProfessorsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'professors',
})

const adminProfessorsListRoute = createRoute({
  getParentRoute: () => adminProfessorsRoute,
  path: '/',
  // Every key is returned (see the login route): the router merges this over the raw query.
  validateSearch: (search: Record<string, unknown>): { q?: string; status?: ProfessorFilter } => ({
    q: typeof search.q === 'string' && search.q.trim() ? search.q.trim().slice(0, 100) : undefined,
    status: PROFESSOR_FILTERS.includes(search.status as ProfessorFilter) ? (search.status as ProfessorFilter) : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/ProfessorsPages'), 'ProfessorsPage'),
})

const adminProfessorRoute = createRoute({
  getParentRoute: () => adminProfessorsRoute,
  path: '$professorId',
  component: lazyRouteComponent(() => import('./pages/ProfessorsPages'), 'ProfessorPage'),
})

// A professor's AI connector usage, limits and connections (MCP-T04).
const adminProfessorMcpRoute = createRoute({
  getParentRoute: () => adminProfessorsRoute,
  path: '$professorId/mcp',
  component: lazyRouteComponent(() => import('./pages/AdminMcpPage'), 'ProfessorMcpPage'),
})

// The AI connector (MCP-T04): usage, alerts, settings and providers.
const adminMcpRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'mcp',
  // Every key is returned (see the login route): the router merges this over the raw query.
  validateSearch: (search: Record<string, unknown>): { tab?: McpTab } => ({
    tab: MCP_TABS.includes(search.tab as McpTab) ? (search.tab as McpTab) : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/AdminMcpPage'), 'AdminMcpPage'),
})

const adminFeedbackRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'feedback',
  component: lazyRouteComponent(() => import('./pages/FeedbackPage'), 'FeedbackPage'),
})

const adminAuditRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'audit',
  component: lazyRouteComponent(() => import('./pages/AuditPage'), 'AuditPage'),
})

const adminYearsRoute = createRoute({
  getParentRoute: () => adminOrgsRoute,
  path: '$orgId/years',
})

const adminYearsListRoute = createRoute({
  getParentRoute: () => adminYearsRoute,
  path: '/',
  component: lazyRouteComponent(() => import('./pages/YearsPage'), 'YearsPage'),
})

const adminYearRoute = createRoute({
  getParentRoute: () => adminYearsRoute,
  path: '$yearId',
  component: lazyRouteComponent(() => import('./pages/YearPage'), 'YearPage'),
})

const adminSemesterRoute = createRoute({
  getParentRoute: () => adminYearsRoute,
  path: '$yearId/semesters/$semesterId',
  component: lazyRouteComponent(() => import('./pages/SemesterPage'), 'SemesterPage'),
})

// The student app (M1-T06): the Classes tab, eager (the students' landing).
const homeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: HomePage,
})

const gradesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/grades',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentAppPages'), 'GradesPage'),
})

// The calendar (M7-T05a): ?month=YYYY-MM (none: this month in the org's zone).
const studentCalendarRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/calendar',
  validateSearch: (search: Record<string, unknown>): { month?: string } => ({ month: parseMonth(search.month) }),
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/CalendarPage'), 'StudentCalendarPage'),
})

// Student projects & internships (M12-T01b).
const studentProjectsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/projects',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentProjectsPages'), 'StudentProjectsPage'),
})

const studentProjectRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/projects/$projectId',
  validateSearch: (search: Record<string, unknown>): { tab?: ProjectTab } => ({
    tab: PROJECT_TABS.includes(search.tab as ProjectTab) && search.tab !== 'overview' ? (search.tab as ProjectTab) : undefined,
  }),
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./workspace/projects/student/StudentProjectPage'), 'StudentProjectPage'),
})

// Student PhD supervision (M13-T01b).
const studentPhdListRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/phd',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentPhdPages'), 'StudentPhdListPage'),
})

const studentPhdDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/phd/$phdId',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentPhdPages'), 'StudentPhdDetailPage'),
})

const studentClassRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/classes/$classId',
  // The page's tabs (docs/specs/web-app.md); an unknown or default value is dropped.
  validateSearch: (search: Record<string, unknown>): { tab?: StudentClassTab } => ({ tab: studentClassTabParam(search.tab) }),
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentAppPages'), 'StudentClassPage'),
})

// The materials reader (M2-T07): one released page or video of the class.
const studentItemRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/classes/$classId/items/$itemId',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentMaterials'), 'StudentItemPage'),
})

// A lab (M4-T02a): its instructions, documents and exercises.
const studentLabRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/classes/$classId/labs/$labId',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentLabs'), 'StudentLabPage'),
})

// The review of a quiz's attempts (M5-T06), once open: the student's answers
// (and the key, by the quiz's mode).
const studentQuizReviewRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/classes/$classId/quizzes/$quizId/review',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/StudentQuizReview'), 'QuizReviewPage'),
})

// The quiz screen (M3-T07): one attempt of the student's.
const attemptRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/home/attempts/$attemptId',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['student']),
  }),
  component: lazyRouteComponent(() => import('./pages/QuizAttempt'), 'QuizAttemptPage'),
})

// The projector's QR deep link (M1-T13): public (signed out, the token
// becomes a ticket and the login comes back); the token is in the fragment.
const checkInRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/c/$sessionId',
  component: lazyRouteComponent(() => import('./pages/StudentCheckIn'), 'CheckInPage'),
})

// A survey's public link (SV-T04): no shell, no account; the token is in the path.
const publicSurveyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/s/$token',
  component: lazyRouteComponent(() => import('./pages/PublicSurvey'), 'PublicSurveyPage'),
})

const forgotRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/forgot',
  component: lazyRouteComponent(() => import('./pages/PasswordPages'), 'ForgotPage'),
})

// The reset email's link: public, the token is in the fragment.
const resetRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/reset',
  component: lazyRouteComponent(() => import('./pages/PasswordPages'), 'ResetPage'),
})

export interface ConsentSearch {
  /** The authorization request to answer (signed in). */
  request?: string
  /** Why the authorization endpoint could not go back to the AI client. */
  error?: string
}

// The AI connector's consent page (MCP-T04): public for its errors; a request
// needs a session, so a visitor signs in first and comes back here.
const consentRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/oauth/consent',
  // Every key is returned (see the login route): the router merges this over the raw query.
  validateSearch: (search: Record<string, unknown>): ConsentSearch => ({
    request: typeof search.request === 'string' && /^[A-Za-z0-9-]{1,100}$/.test(search.request) ? search.request : undefined,
    error: typeof search.error === 'string' && /^[a-z_]{1,64}$/.test(search.error) ? search.error : undefined,
  }),
  beforeLoad: async ({ context, location, search }) => {
    if (!search.request) return
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (!me) throw redirect({ to: '/login', search: { returnTo: location.href } })
  },
  component: lazyRouteComponent(() => import('./pages/OAuthConsentPage'), 'OAuthConsentPage'),
})

// Any signed-in account: its devices.
const accountRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/account',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['platform_admin', 'professor', 'student']),
  }),
  component: lazyRouteComponent(() => import('./pages/AccountPage'), 'AccountPage'),
})

// The invite email's link: public, the token is in the fragment.
const inviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/invite',
  component: lazyRouteComponent(() => import('./pages/InvitePage'), 'InvitePage'),
})

// The class's join QR code and link: public, the code is in the query.
const joinRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/join',
  // Every key is returned (see the login route): the router merges this over the raw query.
  validateSearch: (search: Record<string, unknown>): { code?: string } => {
    const code = typeof search.code === 'string' ? search.code.trim().toUpperCase() : ''
    return { code: /^[A-HJ-NP-Z2-9]{8}$/.test(code) ? code : undefined }
  },
  component: lazyRouteComponent(() => import('./pages/StudentPages'), 'JoinPage'),
})

// A student's signup from a join code (M1-T04a): public; a signed-in visitor
// goes back to the join page.
const signupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/signup',
  validateSearch: (search: Record<string, unknown>): { code?: string } => {
    const code = typeof search.code === 'string' ? search.code.trim().toUpperCase() : ''
    return { code: /^[A-HJ-NP-Z2-9]{8}$/.test(code) ? code : undefined }
  },
  beforeLoad: async ({ context, search }) => {
    if (await context.queryClient.ensureQueryData(meQuery)) throw redirect({ to: '/join', search: { code: search.code } })
  },
  component: lazyRouteComponent(() => import('./pages/StudentPages'), 'SignupPage'),
})

// Email verification: the code (signed in) or the emailed link (#token).
const verifyEmailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/verify-email',
  validateSearch: (search: Record<string, unknown>): { returnTo?: string } => ({ returnTo: safeReturnTo(search.returnTo) }),
  component: lazyRouteComponent(() => import('./pages/StudentPages'), 'VerifyEmailPage'),
})

// The professor workspace. One guard for every page under /workspace.
const workspaceRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workspace',
  beforeLoad: async ({ context, location }) => ({
    account: await requireAccount(context.queryClient, location, ['professor']),
  }),
})

// No org in the URL: the active org, else the only org; with several (and
// none chosen yet) or none, the page lets the professor pick or explains.
const workspaceIndexRoute = createRoute({
  getParentRoute: () => workspaceRoute,
  path: '/',
  beforeLoad: async ({ context, context: { account } }) => {
    if (account.active_org_id) throw redirect({ to: '/workspace/$orgId', params: { orgId: account.active_org_id } })
    const orgs = await context.queryClient.ensureQueryData(myOrgsQuery)
    if (orgs.length === 1) throw redirect({ to: '/workspace/$orgId', params: { orgId: orgs[0]!.id } })
  },
  component: lazyRouteComponent(() => import('./pages/WorkspacePages'), 'WorkspaceHomePage'),
})

// A link into another org switches to it (ROADMAP 2.4), after the server's
// membership check; a refusal is a not-found page.
const workspaceOrgRoute = createRoute({
  getParentRoute: () => workspaceRoute,
  path: '$orgId',
  beforeLoad: async ({ context, params, preload }) => {
    // Never on a preload (hovering a link): only a real navigation switches.
    if (preload || context.account.active_org_id === params.orgId) return
    try {
      await switchOrg(context.queryClient, params.orgId)
    } catch (err) {
      // 404: not my org; 403: a read-only impersonation cannot switch.
      if (isApiError(err) && (err.status === 404 || err.status === 403)) throw notFound()
      throw err
    }
  },
})

const workspaceClassesRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: '/',
  component: lazyRouteComponent(() => import('./pages/ClassesPages'), 'ClassesPage'),
})

const CLASS_TABS = ['overview', 'announcements', 'discussion', 'students', 'attendance', 'materials', 'quizzes', 'assignments', 'labs', 'presentations', 'exams', 'surveys', 'grades', 'settings'] as const
type ClassTabSearch = (typeof CLASS_TABS)[number]

const workspaceClassRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId',
  // chat=reports (M8-T04b): the bell's link to the Discussion tab's "Signalements".
  // UX3-T07: the phone Discussion's place (thread = class or a member id, chat = search or reports, report = the one under review).
  validateSearch: (search: Record<string, unknown>): { tab?: ClassTabSearch; chat?: 'reports' | 'search'; thread?: string; report?: string; preview?: '1' } => ({
    tab: CLASS_TABS.includes(search.tab as ClassTabSearch) && search.tab !== 'overview' ? (search.tab as ClassTabSearch) : undefined,
    chat: search.chat === 'reports' || search.chat === 'search' ? search.chat : undefined,
    thread: typeof search.thread === 'string' && search.thread !== '' && search.thread.length <= 64 ? search.thread : undefined,
    report: typeof search.report === 'string' && search.report !== '' && search.report.length <= 64 ? search.report : undefined,
    preview: search.preview === '1' || search.preview === 1 ? '1' : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/ClassesPages'), 'ClassPage'),
})

// A lab's editor (M4-T01a).
const workspaceLabRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/labs/$labId',
  component: lazyRouteComponent(() => import('./pages/LabPage'), 'LabPage'),
})

// A live lab's projector (UX10-T04): full screen, outside the workspace shell, counts only.
const workspaceLabProjectorRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/labs/$labId/projector',
  component: lazyRouteComponent(() => import('./pages/LabProjector'), 'LabProjectorPage'),
})

// An assignment's editor (M5-T02a).
const workspaceAssignmentRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/assignments/$assignmentId',
  component: lazyRouteComponent(() => import('./pages/AssignmentPage'), 'AssignmentPage'),
})

// An assignment's speed grader (M5-T04b): the student shown and the "to grade only" filter in the URL, so a reload keeps the place.
const workspaceAssignmentGraderRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/assignments/$assignmentId/grade',
  validateSearch: (search: Record<string, unknown>): { student?: string; ungraded?: true } => ({
    student: typeof search.student === 'string' && search.student ? search.student : undefined,
    ungraded: search.ungraded === true || search.ungraded === 'true' || search.ungraded === 1 ? true : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/AssignmentGrader'), 'AssignmentGraderPage'),
})

// A quiz's builder (M3-T05).
const workspaceQuizRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/quizzes/$quizId',
  component: lazyRouteComponent(() => import('./pages/QuizPage'), 'QuizPage'),
})

// One attempt of a quiz, read and graded by its professor (M5-T01c).
const workspaceAttemptReviewRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/quizzes/$quizId/attempts/$attemptId',
  component: lazyRouteComponent(() => import('./pages/AttemptReview'), 'AttemptReviewPage'),
})

// The speed grader of a quiz's essay or code question (M5-T04c): the answer shown (its attempt) and the "to grade only" filter in the URL.
const workspaceQuestionGraderRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/quizzes/$quizId/questions/$questionId/grade',
  validateSearch: (search: Record<string, unknown>): { attempt?: string; ungraded?: true } => ({
    attempt: typeof search.attempt === 'string' && search.attempt ? search.attempt : undefined,
    ungraded: search.ungraded === true || search.ungraded === 'true' || search.ungraded === 1 ? true : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/QuestionGrader'), 'QuestionGraderPage'),
})

// The projector (M1-T12): full screen, outside the workspace shell.
const workspaceProjectorRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/sessions/$sessionId/projector',
  component: lazyRouteComponent(() => import('./pages/ProjectorPage'), 'ProjectorPage'),
})

// The live roster (M1-T14): the laptop's and the phone remote's, full width,
// outside the workspace shell like the projector.
const workspaceLiveRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/sessions/$sessionId/live',
  // `remote`: the phone remote (one student at a time), in the URL so a reload or back keeps it.
  validateSearch: (search: Record<string, unknown>): { remote?: true } => ({
    remote: search.remote === true || search.remote === 'true' || search.remote === 1 || search.remote === '1' ? true : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/LiveRosterPage'), 'LiveRosterPage'),
})

// A student of a class, the professor's page (M1-T20).
const workspaceStudentRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/students/$memberId',
  component: lazyRouteComponent(() => import('./pages/StudentDetailsPage'), 'StudentDetailsPage'),
})

// The printable sign-in sheet (M1-T19): outside the workspace shell.
const workspaceSheetRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'classes/$classId/sheet',
  validateSearch: (search: Record<string, unknown>): { group?: string } => ({
    group: typeof search.group === 'string' && search.group ? search.group : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/SignInSheetPage'), 'SignInSheetPage'),
})

// The professor's calendar (M7-T05a), as the student's.
const workspaceCalendarRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'calendar',
  validateSearch: (search: Record<string, unknown>): { month?: string } => ({ month: parseMonth(search.month) }),
  component: lazyRouteComponent(() => import('./pages/CalendarPage'), 'ProfessorCalendarPage'),
})

// The search page (UX1-T02): the phone's search (the header's field from 768px).
const workspaceSearchRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'search',
  component: lazyRouteComponent(() => import('./pages/SearchPage'), 'SearchPage'),
})

const workspaceCoursesRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'courses',
})

const workspaceCoursesListRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '/',
  component: lazyRouteComponent(() => import('./pages/CoursesPages'), 'CoursesPage'),
})

// tab=questions is the question bank (M3-T01), with its tag and kind filters.
const QUESTION_KINDS: QuestionKind[] = ['single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag', 'matching', 'ordering', 'cloze', 'essay', 'code']
const workspaceCourseRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId',
  validateSearch: (search: Record<string, unknown>): { tab?: 'questions' | 'classes'; tag?: string; kind?: QuestionKind; retired?: boolean; untagged?: boolean; unused?: boolean } => ({
    tab: search.tab === 'questions' || search.tab === 'classes' ? search.tab : undefined,
    tag: search.tab === 'questions' && typeof search.tag === 'string' && search.tag ? search.tag : undefined,
    kind: search.tab === 'questions' && QUESTION_KINDS.includes(search.kind as QuestionKind) ? (search.kind as QuestionKind) : undefined,
    retired: search.tab === 'questions' && search.retired === true ? true : undefined,
    untagged: search.tab === 'questions' && search.untagged === true ? true : undefined,
    unused: search.tab === 'questions' && search.unused === true ? true : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/CoursesPages'), 'CoursePage'),
})

// A question's form (M3-T01): a new one (kind chosen in the form), or one of the bank's.
const workspaceQuestionNewRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId/questions/new',
  component: lazyRouteComponent(() => import('./pages/QuestionPage'), 'NewQuestionPage'),
})

const workspaceQuestionRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId/questions/$questionId',
  component: lazyRouteComponent(() => import('./pages/QuestionPage'), 'QuestionPage'),
})

// The AI drafts' review (UX7-T08): the status filter and the draft in view are in the URL.
const AI_DRAFT_FILTERS = ['ready', 'review', 'duplicate', 'off_source'] as const
const workspaceAiDraftsRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId/ai-drafts',
  validateSearch: (search: Record<string, unknown>): { status?: (typeof AI_DRAFT_FILTERS)[number]; d?: string } => ({
    status: AI_DRAFT_FILTERS.find((s) => s === search.status),
    d: typeof search.d === 'string' && search.d ? search.d : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/AiDraftsReview'), 'AiDraftsReviewPage'),
})

// An AI draft's form (M9-T04b): edited, then accepted into the bank.
const workspaceAiDraftRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId/ai-drafts/$draftId',
  component: lazyRouteComponent(() => import('./pages/QuestionPage'), 'AiDraftPage'),
})

// A page item's editor (M2-T03).
const workspaceCourseItemRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId/items/$itemId',
  component: lazyRouteComponent(() => import('./pages/CourseItemPage'), 'CourseItemPage'),
})

// A section's or chapter's own page (UX6-T08): its items, chapters and releases.
const workspaceCourseSectionRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId/sections/$sectionId',
  component: lazyRouteComponent(() => import('./pages/CourseSectionPage'), 'CourseSectionPage'),
})

// The course's syllabus page (UX6-T08).
const workspaceCourseSyllabusRoute = createRoute({
  getParentRoute: () => workspaceCoursesRoute,
  path: '$courseId/syllabus',
  component: lazyRouteComponent(() => import('./pages/CourseSyllabusPage'), 'CourseSyllabusPage'),
})

// The rubric library (M5-T03a): the list, a new rubric, one rubric's editor.
const workspaceRubricsRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'rubrics',
})

const workspaceRubricsListRoute = createRoute({
  getParentRoute: () => workspaceRubricsRoute,
  path: '/',
  component: lazyRouteComponent(() => import('./pages/RubricsPages'), 'RubricsPage'),
})

const workspaceRubricNewRoute = createRoute({
  getParentRoute: () => workspaceRubricsRoute,
  path: 'new',
  component: lazyRouteComponent(() => import('./pages/RubricsPages'), 'NewRubricPage'),
})

const workspaceRubricRoute = createRoute({
  getParentRoute: () => workspaceRubricsRoute,
  path: '$rubricId',
  component: lazyRouteComponent(() => import('./pages/RubricsPages'), 'RubricPage'),
})

// Projects & internships (M12-T01b): the list and one project's workspace.
const workspaceProjectsRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'projects',
})

const workspaceProjectsListRoute = createRoute({
  getParentRoute: () => workspaceProjectsRoute,
  path: '/',
  // No `state` means the active projects, so `active` is not kept in the URL.
  validateSearch: (search: Record<string, unknown>): { state?: ProjectListState; kind?: ProjectKind; q?: string } => ({
    state:
      search.state === 'all' || search.state === 'completed' || search.state === 'archived' ? search.state : undefined,
    kind: PROJECT_KINDS.includes(search.kind as ProjectKind) ? (search.kind as ProjectKind) : undefined,
    // A hand-written `?q=2026` is read as a number.
    q: typeof search.q === 'string' || typeof search.q === 'number' ? projectSearchTerm(String(search.q)) : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/ProjectsPages'), 'ProjectsPage'),
})

const workspaceProjectRoute = createRoute({
  getParentRoute: () => workspaceProjectsRoute,
  path: '$projectId',
  // PX-T03: the page's tab, kept in the URL (the overview has none).
  validateSearch: (search: Record<string, unknown>): { tab?: ProjectTab } => ({
    tab: PROJECT_TABS.includes(search.tab as ProjectTab) && search.tab !== 'overview' ? (search.tab as ProjectTab) : undefined,
  }),
  component: lazyRouteComponent(() => import('./workspace/projects/ProjectPage'), 'ProjectPage'),
})

// PhD supervision (M13-T01b): the list and one PhD record's workspace.
const workspacePhdRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'phd',
})

const workspacePhdListRoute = createRoute({
  getParentRoute: () => workspacePhdRoute,
  path: '/',
  validateSearch: (search: Record<string, unknown>): { state?: PhdState } => ({
    state: PHD_STATES.includes(search.state as PhdState) ? (search.state as PhdState) : undefined,
  }),
  component: lazyRouteComponent(() => import('./pages/PhdPages'), 'PhdListPage'),
})

const workspacePhdDetailRoute = createRoute({
  getParentRoute: () => workspacePhdRoute,
  path: '$phdId',
  component: lazyRouteComponent(() => import('./pages/PhdPages'), 'PhdDetailPage'),
})

// Global surveys (SG-T04): the professor-level "Sondages", the list and one survey.
const workspaceSurveysRoute = createRoute({
  getParentRoute: () => workspaceOrgRoute,
  path: 'surveys',
})

const workspaceSurveysListRoute = createRoute({
  getParentRoute: () => workspaceSurveysRoute,
  path: '/',
  component: lazyRouteComponent(() => import('./pages/GlobalSurveys'), 'GlobalSurveysPage'),
})

const workspaceSurveyRoute = createRoute({
  getParentRoute: () => workspaceSurveysRoute,
  path: '$surveyId',
  component: lazyRouteComponent(() => import('./pages/GlobalSurveys'), 'GlobalSurveyPage'),
})

// Kit gallery and layout demos: dev server only. The condition is a build-time
// constant, so production bundles contain neither the routes nor the pages.
const devRoutes = import.meta.env.DEV
  ? [
      createRoute({
        getParentRoute: () => rootRoute,
        path: '/dev/kit',
        component: lazyRouteComponent(() => import('./pages/KitGalleryPage'), 'KitGalleryPage'),
      }),
      createRoute({
        getParentRoute: () => rootRoute,
        path: '/dev/auth',
        component: lazyRouteComponent(() => import('./pages/LayoutDemoPages'), 'AuthDemoPage'),
      }),
      createRoute({
        getParentRoute: () => rootRoute,
        path: '/dev/shell',
        component: lazyRouteComponent(() => import('./pages/ShellDemoPage'), 'ProfessorShellDemoPage'),
      }),
      createRoute({
        getParentRoute: () => rootRoute,
        path: '/dev/app-shell',
        component: lazyRouteComponent(() => import('./pages/LayoutDemoPages'), 'AppShellDemoPage'),
      }),
      createRoute({
        getParentRoute: () => rootRoute,
        path: '/dev/student-shell',
        component: lazyRouteComponent(() => import('./pages/LayoutDemoPages'), 'StudentShellDemoPage'),
      }),
    ]
  : []

const routeTree = rootRoute.addChildren([
  indexRoute,
  loginRoute,
  adminRoute.addChildren([
    adminHomeRoute,
    adminOrgsRoute.addChildren([
      adminOrgsListRoute,
      adminOrgRoute,
      adminInvitesRoute,
      adminStudentMergeRoute,
      adminStudentLoginsRoute,
      adminYearsRoute.addChildren([adminYearsListRoute, adminYearRoute, adminSemesterRoute]),
    ]),
    adminProfessorsRoute.addChildren([adminProfessorsListRoute, adminProfessorRoute, adminProfessorMcpRoute]),
    adminMcpRoute,
    adminAuditRoute,
    adminFeedbackRoute,
  ]),
  homeRoute,
  gradesRoute,
  studentCalendarRoute,
  studentProjectsRoute,
  studentProjectRoute,
  studentPhdListRoute,
  studentPhdDetailRoute,
  studentClassRoute,
  studentLabRoute,
  studentItemRoute,
  studentQuizReviewRoute,
  attemptRoute,
  inviteRoute,
  joinRoute,
  signupRoute,
  verifyEmailRoute,
  checkInRoute,
  publicSurveyRoute,
  forgotRoute,
  resetRoute,
  consentRoute,
  accountRoute,
  workspaceRoute.addChildren([
    workspaceIndexRoute,
    workspaceOrgRoute.addChildren([
      workspaceClassesRoute,
      workspaceClassRoute,
      workspaceLabRoute,
      workspaceLabProjectorRoute,
      workspaceQuizRoute,
      workspaceAssignmentRoute,
      workspaceAssignmentGraderRoute,
      workspaceAttemptReviewRoute,
      workspaceQuestionGraderRoute,
      workspaceProjectorRoute,
      workspaceLiveRoute,
      workspaceSheetRoute,
      workspaceStudentRoute,
      workspaceCalendarRoute,
      workspaceSearchRoute,
      workspaceCoursesRoute.addChildren([workspaceCoursesListRoute, workspaceCourseRoute, workspaceCourseItemRoute, workspaceCourseSectionRoute, workspaceCourseSyllabusRoute, workspaceQuestionNewRoute, workspaceQuestionRoute, workspaceAiDraftsRoute, workspaceAiDraftRoute]),
      workspaceRubricsRoute.addChildren([workspaceRubricsListRoute, workspaceRubricNewRoute, workspaceRubricRoute]),
      workspaceProjectsRoute.addChildren([workspaceProjectsListRoute, workspaceProjectRoute]),
      workspacePhdRoute.addChildren([workspacePhdListRoute, workspacePhdDetailRoute]),
      workspaceSurveysRoute.addChildren([workspaceSurveysListRoute, workspaceSurveyRoute]),
    ]),
  ]),
  ...devRoutes,
])

function createAppRouter(queryClient: QueryClient, history: RouterHistory) {
  return createRouter({
    routeTree,
    history,
    context: { queryClient },
    defaultPreload: 'intent',
    // Route data lives in TanStack Query; let it decide freshness.
    defaultPreloadStaleTime: 0,
  })
}

export type AppRouter = ReturnType<typeof createAppRouter>

declare module '@tanstack/react-router' {
  interface Register {
    router: AppRouter
  }
}

export interface AppInstance {
  router: AppRouter
  queryClient: QueryClient
  socket: SocketClient
}

interface CreateAppOptions {
  history?: RouterHistory
  /** Retry transient query failures (off in tests). */
  retry?: boolean
  /** Socket transport and timings (a mock socket in tests). */
  socket?: Pick<SocketClientOptions, 'createSocket' | 'random' | 'backoff'>
}

/** Wires the QueryClient, router and socket together (one instance per app/test). */
export function createApp({ history = createBrowserHistory(), retry = true, socket: socketOptions }: CreateAppOptions = {}): AppInstance {
  // The session ended (expired, signed out elsewhere, account disabled):
  // forget it and send the visitor to login, back to the current page
  // afterwards. Seen as a 401 from any call but /me, or a 4401 socket close.
  const endSession = () => {
    forgetSession(queryClient)
    const { location } = router.state
    if (location.pathname === '/login') return
    void router.navigate({ to: '/login', search: { returnTo: location.href, expired: true } })
  }
  const onError = (err: unknown) => {
    if (isUnauthenticated(err)) endSession()
  }
  const queryClient: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError }),
    mutationCache: new MutationCache({ onError }),
    defaultOptions: {
      queries: {
        // 4xx answers are final; retry only network errors and 5xx.
        retry: (failures, err) => retry && failures < 2 && !(isApiError(err) && err.status >= 400 && err.status < 500),
      },
    },
  })
  const router: AppRouter = createAppRouter(queryClient, history)
  const socket = new SocketClient({
    ...socketOptions,
    queryClient,
    onSessionEnded: endSession,
    // Not through meQuery: a null there would stop the socket before endSession runs.
    checkSession: () =>
      api.get('/app/me').then(
        () => true,
        (err: unknown) => {
          if (isUnauthenticated(err)) return false
          throw err
        },
      ),
  })
  return { router, queryClient, socket }
}
