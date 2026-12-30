import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  AppFormValidationFeedback,
  AppScrollArea,
  AppSelect,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  EmptyState,
  Input,
  Label,
  Switch,
} from '@gewuyou/gkit-ui'
import { AppCodeEditor } from '@gewuyou/gkit-ui/editor'
import { AlertTriangle, CheckCircle2, Layers, Play, ShieldAlert, Snowflake } from 'lucide-react'
import {
  api,
  type PolicyFieldProvenance,
  type PolicySimulationPR,
  type PolicySimulationResponse,
  type RepoOverride,
} from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { PolicySimulationDiffPanel } from './PolicySimulationDiffPanel'

interface PolicySimulatorDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  initialRepo?: string
  initialDraftOverride?: RepoOverride
}

function sourceBadgeVariant(source: PolicyFieldProvenance['source']): 'neutral' | 'info' | 'primary' | 'warning' {
  switch (source) {
    case 'repo_override':
      return 'primary'
    case 'repo_file':
      return 'info'
    case 'draft':
      return 'warning'
    default:
      return 'neutral'
  }
}

function formatProvenanceValue(value: unknown): string {
  if (value === null || value === undefined) return '—'
  if (typeof value === 'boolean' || typeof value === 'number' || typeof value === 'string') return String(value)
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

export function PolicySimulatorDialog({
  open,
  onOpenChange,
  initialRepo,
  initialDraftOverride,
}: PolicySimulatorDialogProps) {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)

  const [selectedRepo, setSelectedRepo] = useState(initialRepo ?? '')
  const [baseBranch, setBaseBranch] = useState('')
  const [diffEnabled, setDiffEnabled] = useState(Boolean(initialDraftOverride))
  const [draftJson, setDraftJson] = useState(() =>
    initialDraftOverride ? JSON.stringify(initialDraftOverride, null, 2) : '',
  )
  const [result, setResult] = useState<PolicySimulationResponse | null>(null)
  const [baselineResult, setBaselineResult] = useState<PolicySimulationResponse | null>(null)

  const { data: reposData } = useQuery({
    queryKey: ['policy-simulator-repos'],
    queryFn: api.listRepos,
    enabled: open,
    staleTime: 30_000,
  })

  const repoOptions = useMemo(() => {
    const names = new Set((reposData?.repos ?? []).map((r) => r.full_name))
    if (selectedRepo) names.add(selectedRepo)
    return [...names].sort().map((name) => ({ value: name, label: name }))
  }, [reposData?.repos, selectedRepo])

  useEffect(() => {
    if (!open) {
      setResult(null)
      setBaselineResult(null)
      return
    }
    if (initialRepo) {
      setSelectedRepo(initialRepo)
      setResult(null)
      setBaselineResult(null)
    }
    if (initialDraftOverride) {
      setDiffEnabled(true)
      setDraftJson(JSON.stringify(initialDraftOverride, null, 2))
    } else {
      setDiffEnabled(false)
      setDraftJson('')
    }
  }, [open, initialRepo, initialDraftOverride])

  useEffect(() => {
    if (!open || initialRepo || repoOptions.length === 0) return
    setSelectedRepo((prev) => prev || repoOptions[0].value)
  }, [open, initialRepo, repoOptions])

  function handleSelectRepo(nextRepo: string) {
    setSelectedRepo(nextRepo)
    setResult(null)
    setBaselineResult(null)
  }

  const simulateMut = useMutation({
    mutationFn: async () => {
      const repo = selectedRepo.trim()
      const branch = baseBranch.trim() || undefined
      let parsedDraft: RepoOverride | undefined
      if (diffEnabled && draftJson.trim()) {
        try {
          parsedDraft = JSON.parse(draftJson) as RepoOverride
        } catch {
          throw new Error(t.p1.policies.draftJsonInvalid)
        }
      }
      if (parsedDraft) {
        const [baseline, draftSim] = await Promise.all([
          api.simulatePolicy({ repo, base_branch: branch }),
          api.simulatePolicy({ repo, base_branch: branch, draft_override: parsedDraft }),
        ])
        return { baseline, result: draftSim }
      }
      const single = await api.simulatePolicy({ repo, base_branch: branch })
      return { baseline: null, result: single }
    },
    onSuccess: ({ baseline, result: nextResult }) => {
      setBaselineResult(baseline)
      setResult(nextResult)
    },
    onError: (err: Error) => {
      if (err.message === t.p1.policies.draftJsonInvalid) {
        showToast('error', t.p1.policies.draftJsonInvalid)
        return
      }
      showToast('error', resolveApiErrorMessage(err, t.apiErrors))
    },
  })

  function handleRun(e: React.FormEvent) {
    e.preventDefault()
    if (!selectedRepo.trim()) return
    simulateMut.mutate()
  }

  function renderPRItem(pr: PolicySimulationPR) {
    return (
      <li
        key={pr.pr_number}
        className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 px-3 py-2 space-y-1 text-xs"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1.5 min-w-0">
            <span className="font-mono font-semibold text-[var(--app-fg)]">#{pr.pr_number}</span>
            <span className="text-[var(--app-fg)] truncate max-w-[260px]">{pr.title}</span>
          </div>
          <div className="flex flex-wrap items-center gap-1 shrink-0">
            {pr.lane && (
              <Badge variant="info" className="font-mono">
                {pr.lane}
              </Badge>
            )}
            {pr.urgent && <Badge variant="warning">{t.policies.simulateUrgentBadge}</Badge>}
            {pr.cycle_detected && <Badge variant="danger">{t.policies.simulateCycleBadge}</Badge>}
            {pr.priority_label && (
              <Badge variant="info" className="font-mono">
                {pr.priority_label}
              </Badge>
            )}
            <Badge variant="neutral" className="font-mono tabular-nums">
              {pr.priority_weight}
            </Badge>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2 text-xs text-[var(--app-fg-muted)]">
          <span className="font-mono">{pr.author}</span>
          <span>→</span>
          <span className="font-mono">{pr.base_branch}</span>
          {pr.depends_on && pr.depends_on.length > 0 && (
            <span className="font-mono">
              {t.policies.simulateDependsOn}: {pr.depends_on.map((n) => `#${n}`).join(', ')}
            </span>
          )}
        </div>
        {pr.reason && <p className="text-xs text-[var(--app-danger)] m-0 break-words">{pr.reason}</p>}
      </li>
    )
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        scrollable={false}
        className="sm:w-[min(96vw,54rem)] p-4 sm:p-6 gap-4"
        data-testid="policy-simulator-dialog"
      >
        <DialogHeader>
          <DialogTitle>{t.policies.simulateTitle}</DialogTitle>
          <DialogDescription>{t.policies.simulateDesc}</DialogDescription>
        </DialogHeader>

        <form onSubmit={handleRun} className="space-y-3 shrink-0">
          <div className="grid grid-cols-1 sm:grid-cols-[1fr_12rem_auto] gap-3 items-end">
            <div className="space-y-1.5 min-w-0">
              <Label htmlFor="sim-repo-input">{t.policies.simulateRepoLabel}</Label>
              {repoOptions.length > 0 ? (
                <AppSelect
                  id="sim-repo-input"
                  layout="field"
                  value={selectedRepo}
                  ariaLabel={t.policies.simulateRepoLabel}
                  onValueChange={handleSelectRepo}
                  options={repoOptions}
                />
              ) : (
                <Input
                  id="sim-repo-input"
                  value={selectedRepo}
                  onChange={(e) => handleSelectRepo(e.target.value)}
                  placeholder={t.policies.simulateRepoPlaceholder}
                  required
                />
              )}
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="sim-base-branch">{t.policies.simulateBaseBranchLabel}</Label>
              <Input
                id="sim-base-branch"
                value={baseBranch}
                onChange={(e) => setBaseBranch(e.target.value)}
                placeholder={t.policies.simulateBaseBranchPlaceholder}
              />
            </div>
            <Button type="submit" disabled={simulateMut.isPending || !selectedRepo.trim()}>
              <Play className="h-4 w-4" />
              <span>{simulateMut.isPending ? t.policies.simulateRunning : t.policies.simulateRun}</span>
            </Button>
          </div>
          <AppFormValidationFeedback
            fieldId="sim-repo-input"
            error={!selectedRepo.trim() ? t.policies.simulateRepoPlaceholder : null}
          />

          <div className="space-y-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3">
            <label className="flex items-center justify-between gap-3 cursor-pointer text-xs">
              <div className="min-w-0">
                <span className="font-semibold text-[var(--app-fg)] block">{t.p1.policies.diffModeToggle}</span>
                <span className="text-[var(--app-fg-muted)]">{t.p1.policies.diffModeDesc}</span>
              </div>
              <Switch
                checked={diffEnabled}
                aria-label={t.p1.policies.diffModeToggle}
                onCheckedChange={setDiffEnabled}
              />
            </label>
            {diffEnabled && (
              <div className="space-y-1">
                <Label htmlFor="sim-draft-json" className="text-xs">
                  {t.p1.policies.draftJsonLabel}
                </Label>
                <AppCodeEditor
                  id="sim-draft-json"
                  language="json"
                  minRows={5}
                  maxHeight={180}
                  value={draftJson}
                  onChange={setDraftJson}
                  ariaLabel={t.p1.policies.draftJsonLabel}
                  placeholder='{"repo_full_name":"acme/app","paused":false,"batch_enabled":true}'
                />
              </div>
            )}
          </div>
        </form>

        <AppScrollArea className="flex-1 min-h-0" viewportClassName="max-h-[52vh] pr-1">
          {!result ? (
            <EmptyState icon={Layers} title={t.policies.simulateEmpty} />
          ) : (
            <div data-testid="policy-simulation-result" className="space-y-4">
              {baselineResult && <PolicySimulationDiffPanel baseline={baselineResult} draft={result} t={t} />}

              <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 px-3.5 py-2.5 text-xs">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant={result.freeze_active ? 'warning' : 'success'}>
                    <Snowflake className="h-3 w-3" />
                    <span>
                      {result.freeze_active
                        ? `${t.policies.simulateFreezeActive}${result.freeze_window_name ? ` (${result.freeze_window_name})` : ''}`
                        : t.policies.simulateFreezeClear}
                    </span>
                  </Badge>
                  <span className="font-mono text-[var(--app-fg-muted)]">
                    {result.repo_full_name} ({result.base_branch})
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <Badge variant="neutral">
                    {t.policies.simulateSummaryEvaluated.replace('{count}', String(result.open_prs_evaluated))}
                  </Badge>
                  <Badge variant="success">
                    {t.policies.simulateSummaryEligible.replace('{count}', String(result.eligible_prs.length))}
                  </Badge>
                  <Badge variant={result.rejected_prs.length > 0 ? 'danger' : 'neutral'}>
                    {t.policies.simulateSummaryRejected.replace('{count}', String(result.rejected_prs.length))}
                  </Badge>
                  <Badge variant="primary">
                    {t.policies.simulateSummaryBatches.replace('{count}', String(result.batch_preview.length))}
                  </Badge>
                </div>
              </div>

              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] flex items-center gap-1.5">
                  <Layers className="h-3.5 w-3.5" />
                  <span>{t.policies.simulateBatchesTitle}</span>
                </h3>
                {result.batch_preview.length === 0 ? (
                  <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.policies.simulateNoBatches}</p>
                ) : (
                  <div className="flex flex-wrap gap-2">
                    {result.batch_preview.map((batch, idx) => (
                      <div
                        key={`${batch.base_branch}-${idx}`}
                        className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2 flex flex-wrap items-center gap-1.5 text-xs"
                      >
                        <Badge variant="primary" className="font-mono">
                          {batch.candidate_kind}
                        </Badge>
                        {batch.lane && (
                          <Badge variant="info" className="font-mono">
                            {batch.lane}
                          </Badge>
                        )}
                        <span className="font-mono text-[var(--app-fg-muted)]">{batch.base_branch}</span>
                        {batch.member_prs.map((pr) => (
                          <Badge key={pr} variant="neutral" className="font-mono">
                            #{pr}
                          </Badge>
                        ))}
                      </div>
                    ))}
                  </div>
                )}
              </section>

              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <section className="space-y-2 min-w-0">
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-success)] flex items-center gap-1.5">
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    <span>{t.policies.simulateEligibleTitle}</span>
                  </h3>
                  {result.eligible_prs.length === 0 ? (
                    <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.policies.simulateNoEligible}</p>
                  ) : (
                    <ul className="space-y-2">{result.eligible_prs.map(renderPRItem)}</ul>
                  )}
                </section>

                <section className="space-y-2 min-w-0">
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-danger)] flex items-center gap-1.5">
                    <ShieldAlert className="h-3.5 w-3.5" />
                    <span>{t.policies.simulateRejectedTitle}</span>
                  </h3>
                  {result.rejected_prs.length === 0 ? (
                    <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.policies.simulateNoRejected}</p>
                  ) : (
                    <ul className="space-y-2">{result.rejected_prs.map(renderPRItem)}</ul>
                  )}
                </section>
              </div>

              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] flex items-center gap-1.5">
                  <AlertTriangle className="h-3.5 w-3.5" />
                  <span>{t.policies.simulateProvenanceTitle}</span>
                </h3>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  {result.provenance.map((p) => (
                    <div
                      key={p.field}
                      className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 px-2.5 py-1.5 flex items-center justify-between gap-2 text-xs min-w-0"
                    >
                      <span className="font-mono text-[var(--app-fg-muted)] truncate">{p.field}</span>
                      <div className="flex items-center gap-1.5 shrink-0">
                        <span className="font-mono font-medium text-[var(--app-fg)] truncate max-w-[120px]">
                          {formatProvenanceValue(p.value)}
                        </span>
                        <Badge variant={sourceBadgeVariant(p.source)} className="text-xs px-1.5 py-0">
                          {t.policies.simulateSources[p.source]}
                        </Badge>
                      </div>
                    </div>
                  ))}
                </div>
              </section>
            </div>
          )}
        </AppScrollArea>

        <DialogFooter className="mt-0 shrink-0">
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t.status.close}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
