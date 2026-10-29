import { QueryClient } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRootRouteWithContext,
  createRoute,
  createRouter,
  lazyRouteComponent,
  type RouterHistory,
} from '@tanstack/react-router'
import { ShellPage } from './pages/ShellPage'

export interface RouterContext {
  queryClient: QueryClient
}

const rootRoute = createRootRouteWithContext<RouterContext>()()

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  component: ShellPage,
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
        component: lazyRouteComponent(() => import('./pages/LayoutDemoPages'), 'ProfessorShellDemoPage'),
      }),
      createRoute({
        getParentRoute: () => rootRoute,
        path: '/dev/student-shell',
        component: lazyRouteComponent(() => import('./pages/LayoutDemoPages'), 'StudentShellDemoPage'),
      }),
    ]
  : []

const routeTree = rootRoute.addChildren([indexRoute, ...devRoutes])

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
}

interface CreateAppOptions {
  history?: RouterHistory
  /** Retry transient query failures (off in tests). */
  retry?: boolean
}

/** Wires the QueryClient and router together (one instance per app/test). */
export function createApp({ history = createBrowserHistory(), retry = true }: CreateAppOptions = {}): AppInstance {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: retry ? 2 : false } } })
  return { router: createAppRouter(queryClient, history), queryClient }
}
