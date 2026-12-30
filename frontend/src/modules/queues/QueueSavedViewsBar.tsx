import { useMemo } from 'react'
import { AppSegmentedControl, Button, Input } from '@gewuyou/gkit-ui'
import { AppSavedViewsBar, useSavedViews, type BuiltInSavedView, type SavedViewRecord } from '@gewuyou/gkit-ui/data'
import { GitBranch, Search, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import {
  BUILT_IN_QUEUE_VIEWS,
  isBuiltInQueueView,
  parseQueueSavedViewFilters,
  QUEUE_SAVED_VIEWS_STORAGE_KEY,
  type BuiltInQueueViewId,
  type QueueSavedViewFilters,
  type QueueStatusFilter,
} from './queueSavedViews'

export function useQueueSavedViewsState({
  urlView,
  statusFilter,
  query,
  locale,
  onSetQuery,
  onUpdateUrlParams,
}: {
  urlView: string | null
  statusFilter: QueueStatusFilter
  query: string
  locale: Locale
  onSetQuery: (q: string) => void
  onUpdateUrlParams: (patch: Record<string, string | null>) => void
}) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const saved = useSavedViews<QueueSavedViewFilters>({
    storageKey: QUEUE_SAVED_VIEWS_STORAGE_KEY,
    defaultActiveId: 'all',
    parseFilters: parseQueueSavedViewFilters,
    onSave: (view) => showToast('success', t.queues.savedViews.savedToast.replace('{name}', view.name)),
    onDelete: (view) => showToast('info', t.queues.savedViews.deletedToast.replace('{name}', view.name)),
  })

  const activeCustomView = useMemo(
    () => (urlView ? (saved.customViews.find((v) => v.id === urlView) ?? null) : null),
    [saved.customViews, urlView],
  )
  const activeViewId = activeCustomView ? activeCustomView.id : isBuiltInQueueView(urlView) ? urlView : 'all'
  const effectiveBuiltInView: BuiltInQueueViewId = activeCustomView
    ? activeCustomView.filters.baseView
    : isBuiltInQueueView(urlView)
      ? urlView
      : 'all'

  const selectBuiltIn = (view: BuiltInQueueViewId) => {
    saved.setActiveViewId(view)
    onUpdateUrlParams({ view: view === 'all' ? null : view })
  }
  const selectCustom = (view: SavedViewRecord<QueueSavedViewFilters>) => {
    saved.setActiveViewId(view.id)
    onSetQuery(view.filters.repoQuery)
    onUpdateUrlParams({
      view: view.id,
      repo: view.filters.repoQuery.trim() || null,
      status: view.filters.statusFilter === 'all' ? null : view.filters.statusFilter,
    })
  }
  const saveCustom = (name: string) => {
    const created = saved.saveView(name, {
      baseView: effectiveBuiltInView,
      statusFilter,
      repoQuery: query.trim(),
    })
    if (created) {
      onUpdateUrlParams({ view: created.id })
    }
  }
  const deleteCustom = (view: SavedViewRecord<QueueSavedViewFilters>) => {
    saved.deleteView(view.id)
    if (activeViewId === view.id) onUpdateUrlParams({ view: null })
  }

  return {
    customViews: saved.customViews,
    activeViewId,
    effectiveBuiltInView,
    selectBuiltIn,
    selectCustom,
    saveCustom,
    deleteCustom,
  }
}

interface QueueSavedViewsBarProps {
  locale: Locale
  activeViewId: string
  counts: Record<BuiltInQueueViewId, number>
  customViews: readonly SavedViewRecord<QueueSavedViewFilters>[]
  onSelectBuiltIn: (view: BuiltInQueueViewId) => void
  onSelectCustom: (view: SavedViewRecord<QueueSavedViewFilters>) => void
  onSaveCustom: (name: string) => void
  onDeleteCustom: (view: SavedViewRecord<QueueSavedViewFilters>) => void
}

export function QueueSavedViewsBar({
  locale,
  activeViewId,
  counts,
  customViews,
  onSelectBuiltIn,
  onSelectCustom,
  onSaveCustom,
  onDeleteCustom,
}: QueueSavedViewsBarProps) {
  const t = getMessages(locale)
  const sv = t.queues.savedViews

  const builtInViews = useMemo<BuiltInSavedView<BuiltInQueueViewId>[]>(() => {
    const builtInLabels: Record<BuiltInQueueViewId, string> = {
      all: sv.all,
      mine: sv.mine,
      active: sv.active,
      held: sv.held,
      blocked_deps: sv.blocked_deps,
      urgent: sv.urgent,
    }
    return BUILT_IN_QUEUE_VIEWS.map((viewId) => ({
      id: viewId,
      label: builtInLabels[viewId],
      count: counts[viewId],
    }))
  }, [counts, sv.active, sv.all, sv.blocked_deps, sv.held, sv.mine, sv.urgent])

  return (
    <AppSavedViewsBar
      testId="queue-saved-views-bar"
      builtInViews={builtInViews}
      activeViewId={activeViewId}
      customViews={customViews}
      onSelectBuiltIn={onSelectBuiltIn}
      onSelectCustom={onSelectCustom}
      onSaveCustom={onSaveCustom}
      onDeleteCustom={onDeleteCustom}
      barLabel={sv.barLabel}
      saveLabel={sv.saveCurrent}
      savePlaceholder={sv.savePlaceholder}
    />
  )
}

export function LiveQueueFilterBar({
  locale,
  query,
  onQueryChange,
  showDag,
  onToggleDag,
  statusFilter,
  onStatusFilterChange,
  statusCounts,
}: {
  locale: Locale
  query: string
  onQueryChange: (val: string) => void
  showDag: boolean
  onToggleDag: () => void
  statusFilter: QueueStatusFilter
  onStatusFilterChange: (next: QueueStatusFilter) => void
  statusCounts: { all: number; active: number; paused: number }
}) {
  const t = getMessages(locale)
  const statusFilterOptions: { value: QueueStatusFilter; label: string }[] = [
    { value: 'all', label: t.queues.filterAll.replace('{count}', String(statusCounts.all)) },
    { value: 'active', label: t.queues.filterActive.replace('{count}', String(statusCounts.active)) },
    { value: 'paused', label: t.queues.filterPaused.replace('{count}', String(statusCounts.paused)) },
  ]
  return (
    <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 sm:gap-3">
      <div className="relative w-full sm:w-80">
        <Search className="h-4 w-4 text-[var(--app-fg-faint)] absolute left-3 top-2.5" aria-hidden="true" />
        <Input
          value={query}
          onChange={(e) => onQueryChange(e.target.value)}
          placeholder={t.queues.searchRepo}
          aria-label={t.queues.searchRepo}
          className={cn('pl-9', query && 'pr-8')}
        />
        {query && (
          <button
            type="button"
            onClick={() => onQueryChange('')}
            aria-label={t.queues.clearFilters}
            className="absolute right-2 top-1/2 -translate-y-1/2 rounded-md p-1 text-[var(--app-fg-faint)] hover:text-[var(--app-fg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)] cursor-pointer"
          >
            <X className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto">
        <Button
          type="button"
          size="sm"
          variant={showDag ? 'secondary' : 'outline'}
          aria-pressed={showDag}
          data-testid="toggle-dag-btn"
          onClick={onToggleDag}
        >
          <GitBranch className="h-3.5 w-3.5" />
          <span>{t.p1.queues.dagToggle}</span>
        </Button>
        <AppSegmentedControl
          value={statusFilter}
          onValueChange={onStatusFilterChange}
          options={statusFilterOptions}
          size="sm"
          scrollable
          ariaLabel={t.queues.statusFilterLabel}
          className="w-full sm:w-auto"
        />
      </div>
    </div>
  )
}
