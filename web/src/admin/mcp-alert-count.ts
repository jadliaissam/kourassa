// The unread MCP alert count in the admin sidebar, read every minute. Kept
// apart from mcp-api.ts because the admin shell is in the app shell and the
// rest of the connector's admin API is not.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'

export const mcpAlertCountKey = ['admin', 'mcp', 'alert-count'] as const

export const mcpAlertCountQuery = queryOptions({
  queryKey: mcpAlertCountKey,
  queryFn: ({ signal }) => api.get<{ unread: number }>('/app/admin/mcp/alerts/count', { signal }).then((r) => r.unread),
  refetchInterval: 60_000,
  refetchIntervalInBackground: false,
})
