import { Activity, Check, Copy, Server } from 'lucide-react'
import type { ForgeProbeResponse, SystemSettingsResponse } from '@/api/client'
import { Badge, Button, DomainCard, Input, Label } from '@gewuyou/gkit-ui'
import { formatDateTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { WebhookDeliveriesSection } from './WebhookDeliveriesSection'

export function SettingsDiagnosticsSection({
  data,
  locale,
  copiedKey,
  probeResult,
  probePending,
  onCopy,
  onProbe,
}: {
  data: SystemSettingsResponse
  locale: Locale
  copiedKey: string | null
  probeResult: ForgeProbeResponse | null
  probePending: boolean
  onCopy: (key: string, value: string) => void
  onProbe: () => void
}) {
  const t = getMessages(locale)
  const td = t.settings.diagnostics
  const storageDriver = data.storage_driver ?? 'sqlite'
  const isPostgres = storageDriver === 'postgres'
  const otelRatePct = Math.round((data.otel_sample_rate ?? 0) * 100)

  return (
    <>
      <DomainCard title={td.endpointsTitle} description={t.settings.sections.diagnosticsDesc} icon={Activity}>
        <div className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="settings-webhook-url">{td.webhookUrl}</Label>
            <div className="flex items-center gap-2 min-w-0">
              <Input id="settings-webhook-url" readOnly value={data.webhook_url} className="font-mono text-xs" />
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label={`${t.settings.copyValue}: ${td.webhookUrl}`}
                onClick={() => onCopy('webhook', data.webhook_url)}
              >
                {copiedKey === 'webhook' ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
              </Button>
            </div>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="settings-oauth-callback-url">{td.oauthCallbackUrl}</Label>
            <div className="flex items-center gap-2 min-w-0">
              <Input
                id="settings-oauth-callback-url"
                readOnly
                value={data.oauth_callback_url}
                className="font-mono text-xs"
              />
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label={`${t.settings.copyValue}: ${td.oauthCallbackUrl}`}
                onClick={() => onCopy('oauth', data.oauth_callback_url)}
              >
                {copiedKey === 'oauth' ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
              </Button>
            </div>
          </div>
        </div>
      </DomainCard>

      <DomainCard title={td.haTitle} description={td.haDesc} icon={Server}>
        <dl
          data-testid="ha-storage-otel-card"
          className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3 text-sm min-w-0"
        >
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.storageDriver}</dt>
            <dd className="mt-1.5">
              <Badge variant={isPostgres ? 'info' : 'neutral'} className="font-mono">
                {isPostgres ? td.storageDriverPostgres : td.storageDriverSqlite}
              </Badge>
            </dd>
          </div>
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.leaderRole}</dt>
            <dd className="mt-1.5">
              <Badge variant={data.is_leader === false ? 'warning' : 'success'} dot>
                {data.is_leader === false ? td.leaderStandby : td.leaderActive}
              </Badge>
            </dd>
          </div>
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.otelStatus}</dt>
            <dd className="mt-1.5">
              <Badge variant={data.otel_enabled ? 'success' : 'neutral'} dot>
                {data.otel_enabled ? td.otelEnabled.replace('{rate}', String(otelRatePct)) : td.otelDisabled}
              </Badge>
            </dd>
          </div>
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.instanceId}</dt>
            <dd className="mt-1 font-mono text-xs text-[var(--app-fg)] break-all">{data.instance_id || '—'}</dd>
          </div>
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.leaderId}</dt>
            <dd className="mt-1 font-mono text-xs text-[var(--app-fg)] break-all">{data.leader_id || '—'}</dd>
          </div>
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.fencingToken}</dt>
            <dd className="mt-1 font-mono text-xs tabular-nums text-[var(--app-fg)]">
              {data.fencing_token != null ? `#${data.fencing_token}` : '—'}
              {data.lease_expires_at && (
                <span className="block text-[var(--app-fg-muted)] mt-0.5">
                  {td.leaseExpiresAt}: {formatDateTime(data.lease_expires_at, locale)}
                </span>
              )}
            </dd>
          </div>
        </dl>
      </DomainCard>

      <DomainCard title={td.runtimeTitle}>
        <dl className="grid grid-cols-1 sm:grid-cols-2 gap-4 text-sm min-w-0">
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.forgeType}</dt>
            <dd className="mt-1 font-mono font-medium text-[var(--app-fg)] break-all">{data.forge_type}</dd>
          </div>
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.authMode}</dt>
            <dd className="mt-1 font-medium text-[var(--app-fg)]">{td.authModes[data.auth_mode]}</dd>
          </div>
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0 sm:col-span-2">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.forgeUrl}</dt>
            <dd className="mt-1 font-mono text-xs text-[var(--app-fg)] break-all">{data.forge_url}</dd>
          </div>
          {!isPostgres && (
            <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0 sm:col-span-2">
              <dt className="text-xs text-[var(--app-fg-muted)]">{td.sqlitePath}</dt>
              <dd className="mt-1 font-mono text-xs text-[var(--app-fg)] break-all">{data.sqlite_path}</dd>
            </div>
          )}
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 min-w-0 sm:col-span-2">
            <dt className="text-xs text-[var(--app-fg-muted)]">{td.envPrStatusRepos}</dt>
            <dd className="mt-1.5 flex flex-wrap gap-1.5">
              {data.env_pr_status_repos.length === 0 ? (
                <span className="text-xs text-[var(--app-fg-muted)]">{td.envPrStatusReposNone}</span>
              ) : (
                data.env_pr_status_repos.map((r) => (
                  <Badge key={r} variant="neutral" className="font-mono">
                    {r}
                  </Badge>
                ))
              )}
            </dd>
          </div>
        </dl>
      </DomainCard>

      <DomainCard
        title={td.probeTitle}
        description={td.probeDesc}
        contentClassName={probeResult ? undefined : 'hidden'}
        actions={
          <Button type="button" size="sm" variant="outline" disabled={probePending} onClick={onProbe}>
            <Activity className="h-3.5 w-3.5" />
            <span>{probePending ? td.probing : td.probeBtn}</span>
          </Button>
        }
      >
        {probeResult && (
          <div
            data-testid="forge-probe-result"
            className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 flex flex-wrap items-center gap-2.5 text-xs"
          >
            <Badge variant={probeResult.ok ? 'success' : 'danger'} dot>
              {probeResult.ok ? td.probeOk : td.probeFail}
            </Badge>
            <Badge variant="neutral" className="font-mono">
              {td.probeLatency.replace('{ms}', String(probeResult.latency_ms))}
            </Badge>
            {probeResult.bot_login && (
              <Badge variant="info" className="font-mono">
                {td.probeBot.replace('{login}', probeResult.bot_login)}
              </Badge>
            )}
            {probeResult.message && !probeResult.ok && (
              <span className="text-[var(--app-danger)] break-all">{probeResult.message}</span>
            )}
          </div>
        )}
      </DomainCard>

      <WebhookDeliveriesSection locale={locale} />
    </>
  )
}
