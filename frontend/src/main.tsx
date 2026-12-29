import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import { loadLocaleMessages } from './locales'
import { useUIStore } from './stores/uiStore'
import { App } from './app/App'

void loadLocaleMessages(useUIStore.getState().locale).then(() => {
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )
})
