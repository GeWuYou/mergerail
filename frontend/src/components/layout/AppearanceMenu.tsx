import { AppAppearanceMenu, AppSegmentedControl, Switch } from '@gewuyou/gkit-ui'
import { AUTO_TIMEZONE } from '@gewuyou/gkit-ui/format'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export interface AppearanceMenuProps {
  triggerClassName?: string
  align?: 'start' | 'center' | 'end'
  showWorkspaceOptions?: boolean
}

export function AppearanceMenu({ triggerClassName, align = 'end', showWorkspaceOptions = false }: AppearanceMenuProps) {
  const {
    theme,
    setTheme,
    accent,
    setAccent,
    locale,
    displayTimezone,
    setDisplayTimezone,
    pageTabsEnabled,
    setPageTabsEnabled,
  } = useUIStore()
  const t = getMessages(locale)
  const timezoneValue = displayTimezone === 'UTC' ? 'UTC' : AUTO_TIMEZONE

  return (
    <AppAppearanceMenu
      theme={theme}
      onThemeChange={setTheme}
      accent={accent}
      onAccentChange={setAccent}
      allowSystemTheme
      title={t.appearance.title}
      modeLabel={t.appearance.mode}
      lightLabel={t.appearance.light}
      darkLabel={t.appearance.dark}
      systemLabel={t.appearance.system}
      accentLabel={t.appearance.accent}
      presetLabels={t.appearance.presets}
      triggerClassName={triggerClassName}
      align={align}
      extraSections={
        showWorkspaceOptions ? (
          <div className="space-y-3 border-t border-[var(--app-border)] pt-3">
            <div className="space-y-1.5">
              <div className="text-xs font-medium text-[var(--app-fg-muted)]">{t.appearance.displayTimezone}</div>
              <AppSegmentedControl
                size="xs"
                value={timezoneValue}
                onValueChange={(next) => setDisplayTimezone(next)}
                ariaLabel={t.appearance.displayTimezone}
                className="w-full"
                options={[
                  { value: AUTO_TIMEZONE, label: t.appearance.timezoneLocal },
                  { value: 'UTC', label: t.appearance.timezoneUtc },
                ]}
              />
            </div>

            <div className="space-y-2.5 border-t border-[var(--app-border)] pt-3">
              <div className="text-xs font-medium text-[var(--app-fg-muted)]">{t.appearance.workspace}</div>
              <div className="flex items-start justify-between gap-3">
                <label htmlFor="appearance-page-tabs-switch" className="min-w-0 flex-1 cursor-pointer space-y-0.5">
                  <span className="block text-xs leading-snug font-medium text-[var(--app-fg)]">
                    {t.appearance.pageTabs}
                  </span>
                  <span className="block text-[11px] leading-snug text-[var(--app-fg-muted)]">
                    {t.appearance.pageTabsDesc}
                  </span>
                  <span className="block pt-0.5 text-[10px] leading-snug text-[var(--app-fg-faint)]">
                    {t.appearance.pageTabsDesktopHint}
                  </span>
                </label>
                <Switch
                  id="appearance-page-tabs-switch"
                  checked={pageTabsEnabled}
                  onCheckedChange={setPageTabsEnabled}
                />
              </div>
            </div>
          </div>
        ) : undefined
      }
    />
  )
}
