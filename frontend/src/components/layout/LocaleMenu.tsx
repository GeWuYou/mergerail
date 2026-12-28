import { AppLocaleMenu } from '@gewuyou/gkit-ui'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export const LOCALE_OPTIONS: readonly { value: Locale; label: string }[] = [
  { value: 'zh-CN', label: '简体中文' },
  { value: 'en', label: 'English' },
]

export interface LocaleMenuProps {
  triggerClassName?: string
}

export function LocaleMenu({ triggerClassName }: LocaleMenuProps = {}) {
  const { locale, setLocale } = useUIStore()
  const t = getMessages(locale)

  return (
    <AppLocaleMenu
      locale={locale}
      options={LOCALE_OPTIONS}
      onLocaleChange={setLocale}
      label={t.appearance.language}
      triggerClassName={triggerClassName}
    />
  )
}
