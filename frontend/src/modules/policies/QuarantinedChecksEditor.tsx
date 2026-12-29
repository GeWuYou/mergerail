import { useState } from 'react'
import { Badge, Button, Input, Label } from '@gewuyou/gkit-ui'
import { Pencil, Plus, ShieldAlert, Trash2, X } from 'lucide-react'
import type { QuarantinedCheck } from '@/api/client'
import { formatDateTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'

type ExpiryPreset = '24h' | '7d' | 'custom' | 'none'

function computePresetIso(preset: '24h' | '7d'): string {
  const hours = preset === '24h' ? 24 : 168
  return new Date(Date.now() + hours * 3600_000).toISOString()
}

function isoToDatetimeLocalValue(iso?: string | null): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function parseCustomExpiryIso(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  const ms = Date.parse(trimmed)
  if (Number.isNaN(ms)) return null
  return new Date(ms).toISOString()
}

export function QuarantinedChecksEditor({
  checks,
  canWritePolicies,
  locale,
  onChange,
  testIdPrefix = 'quarantine-editor',
}: {
  checks: readonly QuarantinedCheck[]
  canWritePolicies: boolean
  locale: Locale
  onChange: (next: QuarantinedCheck[]) => void
  testIdPrefix?: string
}) {
  const t = getMessages(locale)
  const q = t.wave3.quarantine

  const [editingIdx, setEditingIdx] = useState<number | null>(null)
  const [name, setName] = useState('')
  const [reason, setReason] = useState('')
  const [preset, setPreset] = useState<ExpiryPreset>('24h')
  const [customExpiry, setCustomExpiry] = useState('')
  const [formError, setFormError] = useState<string | null>(null)

  function resetDraft() {
    setEditingIdx(null)
    setName('')
    setReason('')
    setPreset('24h')
    setCustomExpiry('')
    setFormError(null)
  }

  function startEdit(idx: number) {
    const entry = checks[idx]
    if (!entry) return
    setEditingIdx(idx)
    setName(entry.name)
    setReason(entry.reason ?? '')
    if (entry.expires_at) {
      setPreset('custom')
      setCustomExpiry(isoToDatetimeLocalValue(entry.expires_at))
    } else {
      setPreset('none')
      setCustomExpiry('')
    }
    setFormError(null)
  }

  function handleSaveEntry() {
    const trimmedName = name.trim()
    if (!trimmedName) {
      setFormError(q.nameRequired)
      return
    }
    let expiresAt: string | null = null
    if (preset === '24h' || preset === '7d') {
      expiresAt = computePresetIso(preset)
    } else if (preset === 'custom') {
      const parsed = parseCustomExpiryIso(customExpiry)
      if (!parsed) {
        setFormError(q.invalidExpiry)
        return
      }
      expiresAt = parsed
    }

    const nextEntry: QuarantinedCheck = {
      name: trimmedName,
      reason: reason.trim() || undefined,
      expires_at: expiresAt,
    }
    const nextList = [...checks]
    if (editingIdx !== null && editingIdx >= 0 && editingIdx < nextList.length) {
      nextList[editingIdx] = nextEntry
    } else {
      const dupIdx = nextList.findIndex((item) => item.name.toLowerCase() === trimmedName.toLowerCase())
      if (dupIdx >= 0) nextList[dupIdx] = nextEntry
      else nextList.push(nextEntry)
    }
    onChange(nextList)
    resetDraft()
  }

  function handleRemove(idx: number) {
    onChange(checks.filter((_, i) => i !== idx))
    if (editingIdx === idx) resetDraft()
  }

  const nowMs = Date.now()

  return (
    <div
      data-testid={testIdPrefix}
      className="space-y-3 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3.5"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="space-y-0.5 min-w-0">
          <div className="flex items-center gap-1.5 text-sm font-semibold text-[var(--app-fg)]">
            <ShieldAlert className="h-4 w-4 text-[var(--app-warning)] shrink-0" aria-hidden="true" />
            <span>{q.title}</span>
            {checks.length > 0 && (
              <Badge variant="warning" className="tabular-nums">
                {checks.length}
              </Badge>
            )}
          </div>
          <p className="text-xs text-[var(--app-fg-muted)] m-0">{q.description}</p>
        </div>
      </div>

      {checks.length === 0 ? (
        <p className="text-xs text-[var(--app-fg-muted)] m-0">{q.empty}</p>
      ) : (
        <ul className="space-y-2 m-0 p-0 list-none">
          {checks.map((entry, idx) => {
            const expired = Boolean(entry.expires_at && Date.parse(entry.expires_at) <= nowMs)
            return (
              <li
                key={`${entry.name}-${idx}`}
                data-testid={`${testIdPrefix}-row-${idx}`}
                className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2 text-xs"
              >
                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                    <code className="font-mono font-semibold text-[var(--app-fg)] break-all">{entry.name}</code>
                    <Badge variant={expired ? 'neutral' : 'warning'}>{expired ? q.expired : q.badge}</Badge>
                    <span className="text-[var(--app-fg-muted)] tabular-nums">
                      {entry.expires_at
                        ? q.expiresAtLabel.replace('{time}', formatDateTime(entry.expires_at, locale))
                        : q.noExpiry}
                    </span>
                  </div>
                  {entry.reason && <p className="text-[var(--app-fg-muted)] m-0 break-words">{entry.reason}</p>}
                </div>
                {canWritePolicies && (
                  <div className="flex items-center gap-1 shrink-0">
                    <Button
                      type="button"
                      size="iconSm"
                      variant="ghost"
                      aria-label={q.editAria.replace('{name}', entry.name)}
                      onClick={() => startEdit(idx)}
                    >
                      <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                    </Button>
                    <Button
                      type="button"
                      size="iconSm"
                      variant="ghost"
                      aria-label={q.removeAria.replace('{name}', entry.name)}
                      onClick={() => handleRemove(idx)}
                    >
                      <Trash2 className="h-3.5 w-3.5 text-[var(--app-danger)]" aria-hidden="true" />
                    </Button>
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}

      {canWritePolicies && (
        <div className="space-y-2.5 border-t border-[var(--app-border)]/70 pt-3">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <div className="space-y-1">
              <Label htmlFor={`${testIdPrefix}-name`}>{q.nameLabel}</Label>
              <Input
                id={`${testIdPrefix}-name`}
                value={name}
                onChange={(e) => {
                  setName(e.target.value)
                  if (formError) setFormError(null)
                }}
                placeholder={q.namePlaceholder}
                className="font-mono text-xs"
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor={`${testIdPrefix}-reason`}>{q.reasonLabel}</Label>
              <Input
                id={`${testIdPrefix}-reason`}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                placeholder={q.reasonPlaceholder}
                className="text-xs"
              />
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs text-[var(--app-fg-muted)]">{q.durationLabel}:</span>
              {(
                [
                  { key: '24h', label: q.preset24h },
                  { key: '7d', label: q.preset7d },
                  { key: 'custom', label: q.presetCustom },
                  { key: 'none', label: q.noExpiry },
                ] as const
              ).map((opt) => (
                <Button
                  key={opt.key}
                  type="button"
                  size="sm"
                  variant={preset === opt.key ? 'secondary' : 'outline'}
                  aria-pressed={preset === opt.key}
                  className="h-7 px-2 text-xs"
                  onClick={() => {
                    setPreset(opt.key)
                    if (formError) setFormError(null)
                  }}
                >
                  {opt.label}
                </Button>
              ))}
            </div>
            <div className="flex items-center gap-1.5">
              {editingIdx !== null && (
                <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={resetDraft}>
                  <X className="h-3.5 w-3.5" aria-hidden="true" />
                  <span>{t.status.cancel}</span>
                </Button>
              )}
              <Button
                type="button"
                size="sm"
                variant="outline"
                data-testid={`${testIdPrefix}-submit`}
                className="h-7 px-2.5 text-xs"
                onClick={handleSaveEntry}
              >
                <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                <span>{editingIdx !== null ? q.updateBtn : q.addBtn}</span>
              </Button>
            </div>
          </div>

          {preset === 'custom' && (
            <div className="space-y-1">
              <Label htmlFor={`${testIdPrefix}-expiry`}>{q.customExpiryLabel}</Label>
              <Input
                id={`${testIdPrefix}-expiry`}
                value={customExpiry}
                onChange={(e) => {
                  setCustomExpiry(e.target.value)
                  if (formError) setFormError(null)
                }}
                placeholder="2026-12-31T23:59:00Z"
                className="font-mono text-xs"
              />
            </div>
          )}

          {formError && (
            <p role="alert" className="text-xs text-[var(--app-danger)] m-0">
              {formError}
            </p>
          )}
        </div>
      )}
    </div>
  )
}
