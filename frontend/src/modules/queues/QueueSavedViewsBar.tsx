import { useMemo } from 'react'
import { AppSavedViewsBar, useSavedViews, type BuiltInSavedView, type SavedViewRecord } from '@gewuyou/gkit-ui/data'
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
