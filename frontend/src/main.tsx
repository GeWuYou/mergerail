import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { AppErrorBoundary, attemptChunkReload, installChunkErrorRecovery } from '@gewuyou/gkit-ui'
import './index.css'
import { getMessages, isLocaleLoaded, loadLocaleMessages, type Locale } from './locales'
import { useUIStore } from './stores/uiStore'
import { App } from './app/App'

const CHUNK_RELOAD_KEY = 'mq_chunk_reload'
const LOCALE_BOOT_TIMEOUT_MS = 8_000

installChunkErrorRecovery({ storageKey: CHUNK_RELOAD_KEY })

function loadLocaleWithTimeout(locale: Locale): Promise<unknown> {
  return new Promise((resolve, reject) => {
    const timer = window.setTimeout(() => {
      reject(new Error(`Timed out loading locale "${locale}"`))
    }, LOCALE_BOOT_TIMEOUT_MS)
    void loadLocaleMessages(locale).then(
      (messages) => {
        window.clearTimeout(timer)
        resolve(messages)
      },
      (err: unknown) => {
        window.clearTimeout(timer)
        reject(err)
      },
    )
  })
}

function renderBootFailureFallback(rootEl: HTMLElement): void {
  rootEl.textContent = ''
  const wrap = document.createElement('div')
  wrap.className = 'min-h-dvh flex items-center justify-center p-6 bg-[var(--app-bg)] text-[var(--app-fg)]'
  const card = document.createElement('div')
  card.className =
    'w-full max-w-md rounded-2xl border border-[var(--app-border)] bg-[var(--app-surface)] p-6 text-center space-y-4 shadow-[var(--app-shadow-card)]'
  const title = document.createElement('h1')
  title.className = 'text-base font-semibold text-[var(--app-fg)]'
  title.textContent = 'Failed to load application resources'
  const desc = document.createElement('p')
  desc.className = 'text-sm text-[var(--app-fg-muted)]'
  desc.textContent =
    'A recent deployment or transient network error prevented startup. Reload to fetch the latest version.'
  const btn = document.createElement('button')
  btn.type = 'button'
  btn.className =
    'inline-flex items-center justify-center rounded-lg border border-[var(--app-border-control)] bg-[var(--app-surface-muted)] px-4 py-2 text-sm font-medium text-[var(--app-fg)] cursor-pointer'
  btn.textContent = 'Reload'
  btn.addEventListener('click', () => window.location.reload())
  card.append(title, desc, btn)
  wrap.append(card)
  rootEl.append(wrap)
}

function renderApp(): void {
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

const initialLocale = useUIStore.getState().locale

void loadLocaleWithTimeout(initialLocale)
  .catch(async () => {
    try {
      // Fallback in memory only; never clobber the user's persisted mq_locale on transient failures.
      const fallbackLocale: Locale = initialLocale === 'en' ? 'zh-CN' : 'en'
      await loadLocaleWithTimeout(fallbackLocale)
      useUIStore.setState({ locale: fallbackLocale })
      return true
    } catch {
      if (attemptChunkReload({ storageKey: CHUNK_RELOAD_KEY })) {
        return false
      }
      const rootEl = document.getElementById('root')
      if (rootEl) renderBootFailureFallback(rootEl)
      return false
    }
  })
  .then((ok) => {
    if (ok !== false) renderApp()
  })
