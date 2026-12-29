import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AppCheckbox, Badge, Button, ConfirmDialog, DomainCard, Input, Label } from '@gewuyou/gkit-ui'
import { AlertTriangle, ArrowRightLeft, Send } from 'lucide-react'
import {
  api,
  type NotificationEventType,
  type NotifyEventType,
  type NotifyTestResponse,
  type SystemSettings,
} from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export const ALL_NOTIFY_EVENTS: readonly NotifyEventType[] = [
  'pr_ejected',
  'batch_fallback',
  'webhook_signature_error',
  'update_available',
  'runner_offline',
]

export function SettingsNotifySection({
  form,
  locale,
  secretConfigured,
  secretInput,
  clearSecret,
  notifyTestResult,
  notifyTestPending,
  onChangeUrl,
  onChangeSecretInput,
  onChangeClearSecret,
  onToggleEvent,
  onTestNotify,
}: {
  form: SystemSettings
  locale: Locale
  secretConfigured: boolean
  secretInput: string
  clearSecret: boolean
  notifyTestResult: NotifyTestResponse | null
  notifyTestPending: boolean
  onChangeUrl: (url: string) => void
  onChangeSecretInput: (secret: string) => void
  onChangeClearSecret: (next: boolean) => void
  onToggleEvent: (ev: NotifyEventType) => void
  onTestNotify: () => void
}) {
  const t = getMessages(locale)
  const showToast = useUIStore((s) => s.showToast)
  const qc = useQueryClient()
  const [confirmNoSecretMigrate, setConfirmNoSecretMigrate] = useState(false)

  const migrateMut = useMutation({
    mutationFn: async () => {
      const url = form.notify_webhook_url.trim()
      if (!url) throw new Error('missing_url')
      const events = (
        form.notify_events && form.notify_events.length > 0 ? form.notify_events : ['pr_ejected', 'batch_fallback']
      ) as NotificationEventType[]
      return api.createNotificationChannel({
        name: t.p1.settings.legacyNotifyDefaultName,
        kind: 'generic_webhook',
        enabled: true,
        target_url: url,
        secret: secretInput.trim() || undefined,
        events,
      })
    },
    onSuccess: () => {
      setConfirmNoSecretMigrate(false)
      showToast('success', t.p1.settings.legacyNotifyMigratedToast)
      void qc.invalidateQueries({ queryKey: ['notification-channels'] })
    },
    onError: (err: Error) => {
      setConfirmNoSecretMigrate(false)
      if (err.message === 'missing_url') {
        showToast('error', t.p1.settings.legacyNotifyNeedUrl)
        return
      }
      showToast('error', resolveApiErrorMessage(err, t.apiErrors))
    },
  })

  function handleMigrateClick() {
    if (secretConfigured && !secretInput.trim()) {
      setConfirmNoSecretMigrate(true)
      return
    }
    migrateMut.mutate()
  }

  return (
    <DomainCard
      title={t.settings.updates.notifyTitle}
      description={t.settings.updates.notifyDesc}
      actions={
        <Button type="button" size="sm" variant="outline" disabled={notifyTestPending} onClick={onTestNotify}>
          <Send className="h-3.5 w-3.5" />
          <span>{notifyTestPending ? t.settings.updates.testing : t.settings.updates.testBtn}</span>
        </Button>
      }
    >
      <div className="space-y-4">
        {/* Deprecation Banner + 1-Click Migration Helper */}
        <div
          role="status"
          data-testid="legacy-notify-deprecation-banner"
          className="rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
        >
          <div className="flex items-start gap-2.5 min-w-0">
            <AlertTriangle className="h-4 w-4 text-[var(--app-warning)] shrink-0 mt-0.5" aria-hidden="true" />
            <div className="space-y-0.5 text-xs min-w-0">
              <div className="font-semibold text-[var(--app-fg)]">{t.p1.settings.legacyNotifyDeprecatedTitle}</div>
              <p className="text-[var(--app-fg-muted)] m-0 leading-relaxed">
                {t.p1.settings.legacyNotifyDeprecatedDesc}
              </p>
            </div>
          </div>
          <Button
            type="button"
            size="sm"
            variant="outline"
            data-testid="migrate-legacy-notify-btn"
            disabled={migrateMut.isPending || !form.notify_webhook_url.trim()}
            onClick={handleMigrateClick}
            className="shrink-0 bg-[var(--app-surface)]"
          >
            <ArrowRightLeft className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{t.p1.settings.legacyNotifyMigrateBtn}</span>
          </Button>
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="settings-notify-url">{t.settings.updates.notifyUrl}</Label>
          <Input
            id="settings-notify-url"
            type="url"
            value={form.notify_webhook_url}
            placeholder={t.settings.updates.notifyUrlPlaceholder}
            onChange={(e) => onChangeUrl(e.target.value)}
          />
        </div>

        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Label htmlFor="settings-notify-secret">{t.settings.updates.notifySecret}</Label>
            <Badge variant={secretConfigured ? 'success' : 'neutral'} data-testid="notify-secret-status">
              {secretConfigured
                ? t.settings.updates.notifySecretConfigured
                : t.settings.updates.notifySecretNotConfigured}
            </Badge>
          </div>
          <Input
            id="settings-notify-secret"
            type="password"
            autoComplete="new-password"
            disabled={clearSecret}
            value={secretInput}
            placeholder={t.settings.updates.notifySecretPlaceholder}
            onChange={(e) => onChangeSecretInput(e.target.value)}
          />
          <p className="text-xs text-[var(--app-fg-muted)]">{t.settings.updates.notifySecretHint}</p>
          {secretConfigured && (
            <label className="inline-flex items-center gap-2 text-xs text-[var(--app-fg-muted)] cursor-pointer select-none pt-1">
              <AppCheckbox
                checked={clearSecret}
                ariaLabel={t.settings.updates.clearSecretLabel}
                onCheckedChange={(next) => {
                  onChangeClearSecret(next)
                  if (next) onChangeSecretInput('')
                }}
              />
              <span>{t.settings.updates.clearSecretLabel}</span>
            </label>
          )}
        </div>

        <div className="space-y-2">
          <Label>{t.settings.updates.notifyEventsLabel}</Label>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            {ALL_NOTIFY_EVENTS.map((ev) => {
              const checked = (form.notify_events ?? []).includes(ev)
              return (
                <label
                  key={ev}
                  className="flex items-center gap-2.5 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 px-3 py-2.5 text-xs sm:text-sm text-[var(--app-fg)] cursor-pointer select-none"
                >
                  <AppCheckbox
                    checked={checked}
                    ariaLabel={t.settings.updates.events[ev]}
                    onCheckedChange={() => onToggleEvent(ev)}
                  />
                  <span className="min-w-0 truncate">{t.settings.updates.events[ev]}</span>
                </label>
              )
            })}
          </div>
        </div>

        <p className="text-xs text-[var(--app-fg-faint)]">{t.settings.updates.testSaveFirstHint}</p>

        {notifyTestResult && (
          <div
            data-testid="notify-test-result"
            className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 flex flex-wrap items-center gap-2.5 text-xs"
          >
            <Badge variant={notifyTestResult.ok ? 'success' : 'danger'} dot>
              {(notifyTestResult.ok ? t.settings.updates.testOk : t.settings.updates.testFail)
                .replace('{status}', String(notifyTestResult.status_code))
                .replace('{ms}', String(notifyTestResult.latency_ms))}
            </Badge>
            {notifyTestResult.error && (
              <span className="text-[var(--app-danger)] break-all">
                {t.settings.updates.testErrorPrefix.replace('{error}', notifyTestResult.error)}
              </span>
            )}
          </div>
        )}
      </div>

      <ConfirmDialog
        open={confirmNoSecretMigrate}
        onOpenChange={(open) => !open && !migrateMut.isPending && setConfirmNoSecretMigrate(false)}
        title={t.p1.settings.legacyNotifySecretWarnTitle}
        description={t.p1.settings.legacyNotifySecretWarnDesc}
        confirmLabel={t.p1.settings.legacyNotifySecretWarnConfirm}
        cancelLabel={t.status.cancel}
        danger
        loading={migrateMut.isPending}
        onConfirm={() => migrateMut.mutate()}
      />
    </DomainCard>
  )
}
