import { useMemo } from 'react'
import { Badge } from '@gewuyou/gkit-ui'
import { AppTextDiff } from '@gewuyou/gkit-ui/editor'
import { ArrowRight, GitCompare, Layers } from 'lucide-react'
import type { PolicySimulationResponse } from '@/api/client'
import type { getMessages } from '@/locales'

type Messages = ReturnType<typeof getMessages>

function stringifyVal(value: unknown): string {
  if (value === null || value === undefined) return '—'
  if (typeof value === 'boolean' || typeof value === 'number' || typeof value === 'string') return String(value)
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

function formatEffectivePolicyText(policy: PolicySimulationResponse['effective_policy']): string {
  const sorted = Object.fromEntries(
    Object.entries(policy as Record<string, unknown>).sort(([a], [b]) => a.localeCompare(b)),
  )
  return JSON.stringify(sorted, null, 2)
}

export function PolicySimulationDiffPanel({
  baseline,
  draft,
  t,
}: {
  baseline: PolicySimulationResponse
  draft: PolicySimulationResponse
  t: Messages
}) {
  const fieldDiffs = useMemo(() => {
    const baseMap = new Map(baseline.provenance.map((p) => [p.field, p]))
    const out: Array<{ field: string; before: string; after: string; source: string }> = []
    for (const next of draft.provenance) {
      const prev = baseMap.get(next.field)
      const beforeStr = stringifyVal(prev?.value)
      const afterStr = stringifyVal(next.value)
      if (beforeStr !== afterStr || next.source === 'draft') {
        out.push({ field: next.field, before: beforeStr, after: afterStr, source: next.source })
      }
    }
    return out
  }, [baseline.provenance, draft.provenance])

  const eligibilityDelta = useMemo(() => {
    const baseEligible = new Set(baseline.eligible_prs.map((p) => p.pr_number))
    const draftEligible = new Set(draft.eligible_prs.map((p) => p.pr_number))
    const newlyEligible = draft.eligible_prs.filter((p) => !baseEligible.has(p.pr_number)).map((p) => `#${p.pr_number}`)
    const newlyRejected = baseline.eligible_prs
      .filter((p) => !draftEligible.has(p.pr_number))
      .map((p) => `#${p.pr_number}`)
    return { newlyEligible, newlyRejected }
  }, [baseline.eligible_prs, draft.eligible_prs])

  const beforePolicyText = useMemo(
    () => formatEffectivePolicyText(baseline.effective_policy),
    [baseline.effective_policy],
  )
  const afterPolicyText = useMemo(() => formatEffectivePolicyText(draft.effective_policy), [draft.effective_policy])

  return (
    <div
      data-testid="policy-simulation-diff"
      className="rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)]/30 p-3.5 space-y-3.5"
    >
      <div className="flex items-center gap-1.5 text-xs font-semibold text-[var(--app-warning)]">
        <GitCompare className="h-3.5 w-3.5" aria-hidden="true" />
        <span>{t.p1.policies.diffPolicyChanges.replace('{count}', String(fieldDiffs.length))}</span>
      </div>

      {fieldDiffs.length === 0 ? (
        <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.p1.policies.diffNoPolicyChanges}</p>
      ) : (
        <div className="space-y-1.5">
          {fieldDiffs.map((diff) => (
            <div
              key={diff.field}
              className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] px-2.5 py-1.5 flex flex-wrap items-center justify-between gap-2 text-xs"
            >
              <span className="font-mono font-medium text-[var(--app-fg)]">{diff.field}</span>
              <div className="flex items-center flex-wrap gap-1.5 font-mono">
                <span className="line-through text-[var(--app-fg-faint)]">{diff.before}</span>
                <ArrowRight className="h-3 w-3 text-[var(--app-fg-faint)]" aria-hidden="true" />
                <span className="font-semibold text-[var(--app-primary-text)]">{diff.after}</span>
                {diff.source === 'draft' && (
                  <Badge variant="warning" className="text-xs px-1.5 py-0">
                    {t.policies.simulateSources.draft}
                  </Badge>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      <div
        className="space-y-1.5 border-t border-[var(--app-border)] pt-2.5 text-xs"
        data-testid="policy-simulation-text-diff"
      >
        <div className="font-semibold text-[var(--app-fg-muted)]">{t.p1.policies.diffRawPolicyTitle}</div>
        <AppTextDiff
          before={beforePolicyText}
          after={afterPolicyText}
          defaultMode="unified"
          beforeLabel={t.p1.policies.diffBefore}
          afterLabel={t.p1.policies.diffAfter}
          contextLines={2}
          maxHeight={260}
        />
      </div>

      <div className="space-y-1.5 border-t border-[var(--app-border)] pt-2.5 text-xs">
        <div className="font-semibold text-[var(--app-fg-muted)]">{t.p1.policies.diffEligibilityDelta}</div>
        {eligibilityDelta.newlyEligible.length === 0 && eligibilityDelta.newlyRejected.length === 0 ? (
          <p className="text-[var(--app-fg-muted)] m-0">{t.p1.policies.diffNoEligibilityDelta}</p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {eligibilityDelta.newlyEligible.length > 0 && (
              <Badge variant="success">
                {t.p1.policies.diffNewlyEligible.replace('{prs}', eligibilityDelta.newlyEligible.join(', '))}
              </Badge>
            )}
            {eligibilityDelta.newlyRejected.length > 0 && (
              <Badge variant="danger">
                {t.p1.policies.diffNewlyRejected.replace('{prs}', eligibilityDelta.newlyRejected.join(', '))}
              </Badge>
            )}
          </div>
        )}
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 border-t border-[var(--app-border)] pt-2.5 text-xs">
        <div className="space-y-1.5">
          <div className="font-semibold text-[var(--app-fg-muted)] flex items-center gap-1">
            <Layers className="h-3 w-3" aria-hidden="true" />
            <span>{t.p1.policies.diffBatchBefore}</span>
          </div>
          {baseline.batch_preview.length === 0 ? (
            <span className="text-[var(--app-fg-faint)]">—</span>
          ) : (
            <div className="flex flex-wrap gap-1">
              {baseline.batch_preview.map((b, i) => (
                <Badge key={i} variant="neutral" className="font-mono text-xs">
                  {b.candidate_kind}: {b.member_prs.map((n) => `#${n}`).join('+')}
                </Badge>
              ))}
            </div>
          )}
        </div>
        <div className="space-y-1.5">
          <div className="font-semibold text-[var(--app-primary-text)] flex items-center gap-1">
            <Layers className="h-3 w-3" aria-hidden="true" />
            <span>{t.p1.policies.diffBatchAfter}</span>
          </div>
          {draft.batch_preview.length === 0 ? (
            <span className="text-[var(--app-fg-faint)]">—</span>
          ) : (
            <div className="flex flex-wrap gap-1">
              {draft.batch_preview.map((b, i) => (
                <Badge key={i} variant="primary" className="font-mono text-xs">
                  {b.candidate_kind}: {b.member_prs.map((n) => `#${n}`).join('+')}
                </Badge>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
