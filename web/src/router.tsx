import { QueryClient } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRootRouteWithContext,
  createRoute,
  createRouter,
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

const routeTree = rootRoute.addChildren([indexRoute])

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
