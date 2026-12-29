import type { MouseEvent } from 'react'
import { Link } from 'react-router-dom'
import { ACCENT_SWATCHES, Badge, Button, Tooltip } from '@gewuyou/gkit-ui'
import { ArrowUpCircle, Check, Monitor, Moon, Pause, Play, Sun } from 'lucide-react'
import { BrandMark } from '@/components/branding/BrandMark'
import { useRealtimePauseControls } from '@/lib/useRealtimeStream'
import { cn } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { LOCALE_OPTIONS } from './LocaleMenu'

export function SidebarBrandSlot({
  collapsed,
  displayVersion,
  hasUpdate,
  latestTag,
  onOpenUpdateModal,
  onGuardedLinkClick,
}: {
  collapsed: boolean
  displayVersion: string
  hasUpdate: boolean
  latestTag?: string
  onOpenUpdateModal: () => void
  onGuardedLinkClick?: (to: string, e: MouseEvent<HTMLAnchorElement>) => void
}) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)

  if (collapsed) {
    return (
      <Tooltip content={`${t.brand} · ${t.nav.dashboard}`}>
        <Link
          to="/"
          aria-label={`${t.brand} - ${t.nav.dashboard}`}
          onClick={(e) => onGuardedLinkClick?.('/', e)}
          className="group relative flex items-center justify-center rounded-xl p-1.5 hover:bg-[var(--app-surface-muted)] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
        >
          <BrandMark className="h-9 w-9 rounded-[10px] shadow-2xs group-hover:scale-[1.04] transition-transform" />
        </Link>
      </Tooltip>
    )
  }

  return (
    <div className="flex items-center gap-3 w-full min-w-0">
      <Link
        to="/"
        aria-label={`${t.brand} - ${t.nav.dashboard}`}
        onClick={(e) => onGuardedLinkClick?.('/', e)}
        className="group relative h-9 w-9 shrink-0 rounded-[10px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
      >
        <BrandMark className="h-9 w-9 rounded-[10px] shadow-2xs group-hover:scale-[1.04] transition-transform" />
      </Link>
      <div className="min-w-0 flex-1">
        <Link
          to="/"
          onClick={(e) => onGuardedLinkClick?.('/', e)}
          className="flex items-center min-h-6 text-sm font-semibold tracking-tight text-[var(--app-fg)] hover:text-[var(--app-primary-text)] truncate leading-tight transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)] rounded"
        >
          {t.brand}
        </Link>
        <button
          type="button"
          onClick={onOpenUpdateModal}
          aria-label={t.update.title}
          className="inline-flex items-center gap-1.5 min-h-6 max-w-full rounded-md px-1 -ml-1 text-left hover:bg-[var(--app-surface-muted)] transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
        >
          <span className="text-xs font-mono text-[var(--app-fg-muted)] truncate">{displayVersion}</span>
          {hasUpdate ? (
            <span className="inline-flex items-center gap-1 rounded-full bg-[var(--app-primary-soft-strong)] text-[var(--app-primary-text)] border border-[var(--app-primary-border)] px-1.5 py-px text-xs font-semibold">
              <ArrowUpCircle className="h-2.5 w-2.5" />
              {latestTag}
            </span>
          ) : (
            <span className="text-xs text-[var(--app-fg-faint)] hover:text-[var(--app-primary-text)] transition-colors">
              · {t.update.checkNow}
            </span>
          )}
        </button>
      </div>
    </div>
  )
}

export function SidebarBotFooter({
  collapsed,
  botInitial,
  botLogin,
  dryRun,
  displayVersion,
  hasUpdate,
  onOpenUpdateModal,
}: {
  collapsed: boolean
  botInitial: string
  botLogin?: string
  dryRun?: boolean
  displayVersion: string
  hasUpdate: boolean
  onOpenUpdateModal: () => void
}) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)

  if (collapsed) {
    return (
      <div className="flex flex-col items-center gap-2">
        <Tooltip content={`${t.update.title} (${displayVersion})`}>
          <Button
            variant={hasUpdate ? 'secondary' : 'ghost'}
            size="icon"
            className="relative"
            onClick={onOpenUpdateModal}
            aria-label={t.update.title}
          >
            <ArrowUpCircle className="h-4.5 w-4.5" />
            {hasUpdate && (
              <span className="absolute top-1.5 right-1.5 flex h-2.5 w-2.5">
                <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-[var(--app-primary)] opacity-75" />
                <span className="relative inline-flex rounded-full h-2.5 w-2.5 bg-[var(--app-primary)]" />
              </span>
            )}
          </Button>
        </Tooltip>
        <Tooltip content={`${botLogin || 'bot'} · ${dryRun ? t.status.dryRun : t.status.live}`}>
          <div
            tabIndex={0}
            aria-label={`${botLogin || 'bot'} · ${dryRun ? t.status.dryRun : t.status.live}`}
            className="mx-auto h-10 w-10 rounded-xl bg-[var(--app-surface-muted)] border border-[var(--app-border)] flex items-center justify-center font-mono text-xs font-semibold text-[var(--app-fg)] relative focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
          >
            {botInitial}
            <span
              className={cn(
                'absolute -bottom-0.5 -right-0.5 h-3 w-3 rounded-full border-2 border-[var(--app-surface)]',
                dryRun ? 'bg-[var(--app-warning)]' : 'bg-[var(--app-success)]',
              )}
            />
          </div>
        </Tooltip>
      </div>
    )
  }

  return (
    <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 p-3 space-y-2.5">
      <div className="flex items-center gap-2.5 min-w-0">
        <span className="h-8 w-8 shrink-0 rounded-lg bg-[var(--app-primary-soft)] border border-[var(--app-primary-border)] text-[var(--app-primary-text)] font-mono text-xs font-bold flex items-center justify-center">
          {botInitial}
        </span>
        <div className="min-w-0 flex-1">
          <div className="text-xs text-[var(--app-fg-faint)] leading-none">{t.status.bot}</div>
          <div className="text-xs font-mono font-semibold text-[var(--app-fg)] truncate mt-1">{botLogin || '—'}</div>
        </div>
      </div>
      <div className="flex items-center justify-between pt-2 border-t border-[var(--app-border)]/70">
        {dryRun ? (
          <Badge variant="warning" dot>
            {t.status.dryRun}
          </Badge>
        ) : (
          <Badge variant="success" dot pulse>
            {t.status.live}
          </Badge>
        )}
      </div>
    </div>
  )
}

export function MobileMoreSheetFooter({
  botInitial,
  botLogin,
  dryRun,
  displayVersion,
  hasUpdate,
  latestTag,
  onOpenUpdateModal,
}: {
  botInitial: string
  botLogin?: string
  dryRun?: boolean
  displayVersion: string
  hasUpdate: boolean
  latestTag?: string
  onOpenUpdateModal: () => void
}) {
  const locale = useUIStore((s) => s.locale)
  const setLocale = useUIStore((s) => s.setLocale)
  const theme = useUIStore((s) => s.theme)
  const setTheme = useUIStore((s) => s.setTheme)
  const accent = useUIStore((s) => s.accent)
  const setAccent = useUIStore((s) => s.setAccent)
  const t = getMessages(locale)

  return (
    <div className="w-full space-y-3">
      <div className="sm:hidden space-y-2.5">
        <div className="flex items-center justify-between gap-2">
          <div className="inline-flex items-center rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] p-0.5">
            {(
              [
                { value: 'light', label: t.appearance.light, Icon: Sun },
                { value: 'dark', label: t.appearance.dark, Icon: Moon },
                { value: 'system', label: t.appearance.system, Icon: Monitor },
              ] as const
            ).map(({ value, label, Icon }) => (
              <button
                key={value}
                type="button"
                onClick={() => setTheme(value)}
                aria-pressed={theme === value}
                aria-label={label}
                className={cn(
                  'inline-flex h-9 w-9 items-center justify-center rounded-md transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]',
                  theme === value
                    ? 'bg-[var(--app-primary-soft)] text-[var(--app-primary-text)]'
                    : 'text-[var(--app-fg-muted)] hover:text-[var(--app-fg)]',
                )}
              >
                <Icon className="h-4 w-4" />
              </button>
            ))}
          </div>

          <div className="inline-flex items-center gap-1" role="group" aria-label={t.appearance.accent}>
            {ACCENT_SWATCHES.map((sw) => {
              const active = accent === sw.id
              return (
                <button
                  key={sw.id}
                  type="button"
                  onClick={() => setAccent(sw.id)}
                  aria-pressed={active}
                  aria-label={t.appearance.presets[sw.id]}
                  className={cn(
                    'inline-flex h-9 w-9 items-center justify-center rounded-lg border transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]',
                    active
                      ? 'border-[var(--app-primary)] bg-[var(--app-primary-soft)]'
                      : 'border-transparent hover:bg-[var(--app-surface-hover)]',
                  )}
                >
                  <span
                    className="h-4 w-4 rounded-full flex items-center justify-center text-[var(--app-on-primary)]"
                    style={{ backgroundColor: sw.swatchToken }}
                  >
                    {active && <Check className="h-2.5 w-2.5" />}
                  </span>
                </button>
              )
            })}
          </div>
        </div>
        <div
          role="group"
          aria-label={t.appearance.language}
          className="grid grid-cols-2 gap-1 rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] p-0.5"
        >
          {LOCALE_OPTIONS.map((opt) => {
            const active = locale === opt.value
            return (
              <button
                key={opt.value}
                type="button"
                onClick={() => setLocale(opt.value)}
                aria-pressed={active}
                className={cn(
                  'h-9 rounded-md text-xs font-medium transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]',
                  active
                    ? 'bg-[var(--app-primary-soft)] text-[var(--app-primary-text)]'
                    : 'text-[var(--app-fg-muted)] hover:text-[var(--app-fg)]',
                )}
              >
                {opt.label}
              </button>
            )
          })}
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2">
        <div className="flex items-center gap-2 min-w-0">
          <span className="h-6 w-6 shrink-0 rounded-md bg-[var(--app-primary-soft)] border border-[var(--app-primary-border)] text-[var(--app-primary-text)] font-mono text-xs font-bold flex items-center justify-center">
            {botInitial}
          </span>
          <span className="text-xs font-mono font-medium text-[var(--app-fg)] truncate max-w-[9rem]">
            {botLogin || '—'}
          </span>
          {dryRun ? (
            <Badge variant="warning" dot className="shrink-0">
              {t.status.dryRun}
            </Badge>
          ) : (
            <Badge variant="success" dot pulse className="shrink-0">
              {t.status.live}
            </Badge>
          )}
        </div>
        <button
          type="button"
          onClick={onOpenUpdateModal}
          aria-label={t.update.title}
          className="inline-flex items-center gap-1.5 min-h-8 rounded-lg px-2 text-xs text-[var(--app-fg-muted)] hover:bg-[var(--app-surface-muted)] hover:text-[var(--app-fg)] transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
        >
          <span className="font-mono">{displayVersion}</span>
          {hasUpdate ? (
            <span className="inline-flex items-center gap-1 rounded-full bg-[var(--app-primary-soft-strong)] text-[var(--app-primary-text)] border border-[var(--app-primary-border)] px-1.5 py-px text-xs font-semibold">
              <ArrowUpCircle className="h-2.5 w-2.5" />
              {latestTag}
            </span>
          ) : (
            <span className="text-xs text-[var(--app-fg-faint)]">· {t.update.checkNow}</span>
          )}
        </button>
      </div>
    </div>
  )
}

export function RealtimePauseBanner({ className }: { className?: string }) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const { paused, bufferedCount, pause, resume } = useRealtimePauseControls()

  if (!paused) {
    return (
      <Button
        type="button"
        variant="outline"
        size="sm"
        data-testid="sse-pause-btn"
        onClick={pause}
        className={className}
      >
        <Pause className="h-3.5 w-3.5" aria-hidden="true" />
        <span>{t.realtimeBuffer.pauseBtn}</span>
      </Button>
    )
  }

  return (
    <div
      role="status"
      data-testid="sse-paused-banner"
      className={cn(
        'rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs',
        className,
      )}
    >
      <div className="flex items-center flex-wrap gap-2 min-w-0">
        <Badge variant="warning" dot>
          {t.realtimeBuffer.pausedLabel}
        </Badge>
        <span className="text-[var(--app-fg)]">
          {bufferedCount > 0
            ? t.realtimeBuffer.bufferedHint.replace('{count}', String(bufferedCount))
            : t.realtimeBuffer.pausedNoUpdates}
        </span>
      </div>
      <Button type="button" size="sm" variant="outline" data-testid="sse-resume-btn" onClick={resume}>
        <Play className="h-3.5 w-3.5" aria-hidden="true" />
        <span>{t.realtimeBuffer.resumeBtn}</span>
      </Button>
    </div>
  )
}
