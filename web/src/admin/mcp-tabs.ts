// The tabs of /admin/mcp (the `tab` search parameter; usage by default). Kept
// apart from mcp-api.ts so the router's search check does not pull the admin
// API into the app shell.
export const MCP_TABS = ['usage', 'alerts', 'settings', 'providers'] as const
export type McpTab = (typeof MCP_TABS)[number]
