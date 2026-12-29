import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  AppDrawer,
  AppErrorFeedback,
  AppScrollArea,
  Badge,
  Button,
  EmptyState,
  Input,
  Skeleton,
  Switch,
} from '@gewuyou/gkit-ui'
import { FileCode2, Pencil, Search, ShieldCheck } from 'lucide-react'
import { api, type PolicyFieldProvenance } from '@/api/client'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { cn, splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

type ProvenanceSourceFilter = 'all' | 'default' | 'global' | 'repo_file' | 'repo_override'

export interface EffectivePolicyDrawerProps {
  repoFullName: string | null
  baseBranch?: string
  onClose: () => void
  onEditRepoOverride?: (repoFullName: string) => void
}

function effectiveSourceBadgeVariant(
  source: PolicyFieldProvenance['source'],
): 'neutral' | 'info' | 'primary' | 'warning' {
  switch (source) {
    case 'global':
      return 'info'
    case 'repo_file':
      return 'primary'
    case 'repo_override':
    case 'draft':
      return 'warning'
    default:
      return 'neutral'
  }
}

function formatEffectiveValue(value: unknown): string {
  if (value === null || value === undefined) return '—'
  if (typeof value === 'boolean' || typeof value === 'number' || typeof value === 'string') {
    return String(value) || '""'
  }
  if (Array.isArray(value)) {
    return value.length === 0 ? '[]' : value.map((v) => formatEffectiveValue(v)).join(', ')
  }
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

export function EffectivePolicyDrawer({
  repoFullName,
  baseBranch,
  onClose,
  onEditRepoOverride,
}: EffectivePolicyDrawerProps) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const te = t.policies.effectivePolicy
  const navigate = useNavigate()
  const { can } = useAuthCapabilities()
  const canWritePolicies = can('policies.write')

  const [sourceFilter, setSourceFilter] = useState<ProvenanceSourceFilter>('all')
  const [search, setSearch] = useState('')
  const [overridesOnly, setOverridesOnly] = useState(false)

  const parsed = useMemo(() => (repoFullName ? splitRepoPath(repoFullName) : null), [repoFullName])

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['repo-effective-policy', repoFullName ?? '', baseBranch ?? ''],
    queryFn: () =>
      api.getRepoEffectivePolicy(parsed!.owner, parsed!.repo, {
        ...(baseBranch ? { base_branch: baseBranch } : {}),
        include_repo_file: true,
      }),
    enabled: Boolean(parsed),
    staleTime: 15_000,
    retry: false,
  })

  const provenance = useMemo(() => data?.provenance ?? [], [data?.provenance])

  const sourceCounts = useMemo(() => {
    const counts: Record<ProvenanceSourceFilter, number> = {
      all: provenance.length,
      default: 0,
      global: 0,
      repo_file: 0,
      repo_override: 0,
    }
    for (const item of provenance) {
      if (item.source === 'default') counts.default += 1
      else if (item.source === 'global') counts.global += 1
      else if (item.source === 'repo_file') counts.repo_file += 1
      else if (item.source === 'repo_override') counts.repo_override += 1
    }
    return counts
  }, [provenance])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return provenance.filter((item) => {
      if (overridesOnly && item.source === 'default') return false
      if (sourceFilter !== 'all' && item.source !== sourceFilter) return false
      if (!q) return true
      return item.field.toLowerCase().includes(q) || formatEffectiveValue(item.value).toLowerCase().includes(q)
    })
  }, [overridesOnly, provenance, search, sourceFilter])

  const sourcePills: Array<{ key: ProvenanceSourceFilter; label: string }> = [
    { key: 'all', label: te.filterAll.replace('{count}', String(sourceCounts.all)) },
    { key: 'default', label: `${t.policies.simulateSources.default} (${sourceCounts.default})` },
    { key: 'global', label: `${t.policies.simulateSources.global} (${sourceCounts.global})` },
    { key: 'repo_file', label: `${t.policies.simulateSources.repo_file} (${sourceCounts.repo_file})` },
    { key: 'repo_override', label: `${t.policies.simulateSources.repo_override} (${sourceCounts.repo_override})` },
  ]

  function handleEditOverride() {
    if (!repoFullName) return
    onClose()
    if (onEditRepoOverride) {
      onEditRepoOverride(repoFullName)
      return
    }
    navigate(`/policies?tab=repos&edit_repo=${encodeURIComponent(repoFullName)}`)
  }

  return (
    <AppDrawer
      open={Boolean(repoFullName)}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) onClose()
      }}
      side="auto"
      size="lg"
      scrollable={false}
      title={repoFullName ? `${te.title} — ${repoFullName}` : te.title}
      description={te.description}
      footer={
        <div className="flex flex-wrap items-center justify-between gap-2 w-full">
          {canWritePolicies && repoFullName ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              data-testid="effective-policy-edit-override-btn"
              onClick={handleEditOverride}
            >
              <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
              <span>{te.editRepoOverrideBtn}</span>
            </Button>
          ) : (
            <span />
          )}
          <Button type="button" size="sm" variant="outline" onClick={onClose}>
            {t.status.close}
          </Button>
        </div>
      }
    >
      <div data-testid="effective-policy-drawer" className="flex flex-col h-full min-h-0 gap-3">
        {isError && !data ? (
          <AppErrorFeedback message={t.status.loadFailed} retryLabel={t.status.retry} onRetry={() => void refetch()} />
        ) : isLoading && !data ? (
          <div className="space-y-2.5">
            <Skeleton className="h-9 w-full rounded-lg" />
            <Skeleton className="h-10 w-full rounded-lg" />
            <Skeleton className="h-10 w-full rounded-lg" />
            <Skeleton className="h-10 w-full rounded-lg" />
          </div>
        ) : data ? (
          <>
            <div className="flex flex-wrap items-center gap-1.5 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 px-3 py-2 text-xs shrink-0">
              <Badge variant="neutral" className="font-mono" data-testid="effective-policy-branch">
                {`${te.branchLabel}: ${data.base_branch}`}
              </Badge>
              <Badge variant="neutral" className="font-mono" data-testid="effective-policy-pool">
                {`${te.poolLabel}: ${data.pool_name || 'default'}`}
              </Badge>
              <Badge
                variant={data.repo_file_present ? 'primary' : 'neutral'}
                data-testid="effective-policy-repo-file-status"
              >
                <FileCode2 className="h-3 w-3" aria-hidden="true" />
                <span>{data.repo_file_present ? te.repoFilePresent : te.repoFileAbsent}</span>
              </Badge>
              <span className="ml-auto text-xs text-[var(--app-fg-muted)] tabular-nums">
                {te.fieldCount
                  .replace('{shown}', String(filtered.length))
                  .replace('{total}', String(provenance.length))}
              </span>
            </div>

            <div className="space-y-2.5 shrink-0">
              <div className="flex flex-col sm:flex-row sm:items-center gap-2.5">
                <div className="relative flex-1 min-w-0">
                  <Search className="h-4 w-4 text-[var(--app-fg-faint)] absolute left-3 top-2.5" aria-hidden="true" />
                  <Input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder={te.searchPlaceholder}
                    aria-label={te.searchPlaceholder}
                    data-testid="effective-policy-search"
                    className="pl-9"
                  />
                </div>
                <label className="inline-flex items-center gap-2 text-xs font-medium text-[var(--app-fg)] cursor-pointer select-none shrink-0">
                  <Switch
                    checked={overridesOnly}
                    aria-label={te.overridesOnly}
                    data-testid="effective-policy-overrides-only"
                    onCheckedChange={setOverridesOnly}
                  />
                  <span>{te.overridesOnly}</span>
                </label>
              </div>

              <div role="group" aria-label={te.sourceFilterLabel} className="flex flex-wrap items-center gap-1.5">
                {sourcePills.map((pill) => {
                  const active = sourceFilter === pill.key
                  return (
                    <button
                      key={pill.key}
                      type="button"
                      aria-pressed={active}
                      data-testid={`effective-policy-source-${pill.key}`}
                      onClick={() => setSourceFilter(pill.key)}
                      className={cn(
                        'inline-flex items-center rounded-full border px-2.5 py-1 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]',
                        active
                          ? 'border-[var(--app-primary-border)] bg-[var(--app-primary-soft)] text-[var(--app-primary-text)]'
                          : 'border-[var(--app-border)] bg-[var(--app-surface)] text-[var(--app-fg-muted)] hover:bg-[var(--app-surface-hover)] hover:text-[var(--app-fg)]',
                      )}
                    >
                      {pill.label}
                    </button>
                  )
                })}
              </div>
            </div>

            <AppScrollArea className="flex-1 min-h-0" viewportClassName="max-h-[55vh] pr-1">
              {filtered.length === 0 ? (
                <EmptyState icon={ShieldCheck} title={te.emptyFiltered} />
              ) : (
                <ul data-testid="effective-policy-rows" className="space-y-1.5">
                  {filtered.map((item) => (
                    <li
                      key={item.field}
                      data-testid={`effective-policy-row-${item.field}`}
                      className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2 flex flex-wrap items-center justify-between gap-2 text-xs"
                    >
                      <span className="font-mono font-medium text-[var(--app-fg)] break-all">{item.field}</span>
                      <div className="flex flex-wrap items-center gap-2 min-w-0 max-w-full">
                        <span className="font-mono text-[var(--app-fg-muted)] break-all">
                          {formatEffectiveValue(item.value)}
                        </span>
                        <Badge variant={effectiveSourceBadgeVariant(item.source)} className="shrink-0">
                          {t.policies.simulateSources[item.source]}
                        </Badge>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </AppScrollArea>
          </>
        ) : null}
      </div>
    </AppDrawer>
  )
}
