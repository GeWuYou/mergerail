import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { AppErrorBoundary } from '@gewuyou/gkit-ui'
import './index.css'
import { getMessages, isLocaleLoaded, loadLocaleMessages } from './locales'
import { useUIStore } from './stores/uiStore'
import { App } from './app/App'

function renderApp() {
  const rootEl = document.getElementById('root')
  if (!rootEl) return
  const locale = useUIStore.getState().locale
  const msgs = isLocaleLoaded(locale) ? getMessages(locale) : undefined
  createRoot(rootEl).render(
    <StrictMode>
      <AppErrorBoundary
        title={msgs?.status.unexpectedErrorTitle}
        retryLabel={msgs?.status.retry}
        onReset={() => window.location.reload()}
      >
        <App />
      </AppErrorBoundary>
    </StrictMode>,
  )
}

void loadLocaleMessages(useUIStore.getState().locale)
  .catch(async () => {
    try {
      useUIStore.getState().setLocale('en')
      await loadLocaleMessages('en')
      return true
    } catch {
      const rootEl = document.getElementById('root')
      if (rootEl) {
        rootEl.textContent = 'Failed to load application resources. Please reload the page.'
      }
      return false
    }
  })
  .then((ok) => {
    if (ok !== false) renderApp()
  })
