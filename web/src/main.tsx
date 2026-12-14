import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import { App } from './App'
import { createApp } from './router'
import { initTheme } from './theme'
import { installErrorReporting } from './observability/log'

initTheme()
// Uncaught errors go to the API's logs (docs/ops/monitoring.md); off in dev.
installErrorReporting()
const app = createApp()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App app={app} />
  </StrictMode>,
)
