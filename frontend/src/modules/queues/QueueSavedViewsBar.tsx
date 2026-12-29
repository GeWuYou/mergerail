import { useMemo, useState } from 'react'
import { Bookmark, BookmarkPlus, Trash2, X } from 'lucide-react'
import { Badge, Button, Input } from '@gewuyou/gkit-ui'
import { cn } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import {
  buildCustomViewSlug,
  BUILT_IN_QUEUE_VIEWS,
  isBuiltInQueueView,
  isItemLevelQueueView,
  loadCustomQueueViews,
  saveCustomQueueViews,
  type BuiltInQueueViewId,
  type CustomQueueSavedView,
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
  const [customViews, setCustomViews] = useState<CustomQueueSavedView[]>(() => loadCustomQueueViews())

  const activeCustomView = useMemo(
    () => (urlView ? (customViews.find((v) => v.id === urlView) ?? null) : null),
    [customViews, urlView],
  )
  const activeViewId = activeCustomView ? activeCustomView.id : isBuiltInQueueView(urlView) ? urlView : 'all'
  const effectiveBuiltInView: BuiltInQueueViewId = activeCustomView
    ? activeCustomView.baseView
    : isBuiltInQueueView(urlView)
      ? urlView
      : 'all'

  const selectBuiltIn = (view: BuiltInQueueViewId) => onUpdateUrlParams({ view: view === 'all' ? null : view })
  const selectCustom = (view: CustomQueueSavedView) => {
    onSetQuery(view.repoQuery)
    onUpdateUrlParams({
      view: view.id,
      repo: view.repoQuery.trim() || null,
      status: view.statusFilter === 'all' ? null : view.statusFilter,
    })
  }
  const saveCustom = (name: string) => {
    const id = buildCustomViewSlug(name, new Set(customViews.map((v) => v.id)))
    const nextView: CustomQueueSavedView = {
      id,
      name,
      baseView: effectiveBuiltInView,
      statusFilter,
      repoQuery: query.trim(),
    }
    const nextList = [...customViews, nextView]
    setCustomViews(nextList)
    saveCustomQueueViews(nextList)
    onUpdateUrlParams({ view: id })
    showToast('success', t.queues.savedViews.savedToast.replace('{name}', name))
  }
  const deleteCustom = (view: CustomQueueSavedView) => {
    const nextList = customViews.filter((v) => v.id !== view.id)
    setCustomViews(nextList)
    saveCustomQueueViews(nextList)
    if (activeViewId === view.id) onUpdateUrlParams({ view: null })
    showToast('info', t.queues.savedViews.deletedToast.replace('{name}', view.name))
  }

  return {
    customViews,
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
  customViews: readonly CustomQueueSavedView[]
  onSelectBuiltIn: (view: BuiltInQueueViewId) => void
  onSelectCustom: (view: CustomQueueSavedView) => void
  onSaveCustom: (name: string) => void
  onDeleteCustom: (view: CustomQueueSavedView) => void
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
  const [savingOpen, setSavingOpen] = useState(false)
  const [viewName, setViewName] = useState('')
  const [nameError, setNameError] = useState<string | null>(null)

  const builtInLabels: Record<BuiltInQueueViewId, string> = {
    all: sv.all,
    active: sv.active,
    held: sv.held,
    blocked_deps: sv.blocked_deps,
    urgent: sv.urgent,
  }

  function handleSaveSubmit(e: React.FormEvent) {
    e.preventDefault()
    const trimmed = viewName.trim()
    if (!trimmed) {
      setNameError(sv.nameRequired)
      return
    }
    onSaveCustom(trimmed)
    setViewName('')
    setNameError(null)
    setSavingOpen(false)
  }

  return (
    <div
      data-testid="queue-saved-views-bar"
      className="flex flex-col gap-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2.5"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div role="group" aria-label={sv.barLabel} className="flex flex-wrap items-center gap-1.5 min-w-0">
          {BUILT_IN_QUEUE_VIEWS.map((viewId) => {
            const active = activeViewId === viewId
            const count = counts[viewId]
            const unitLabel = isItemLevelQueueView(viewId) ? sv.prUnit : sv.repoUnit
            return (
              <Button
                key={viewId}
                type="button"
                size="sm"
                variant={active ? 'secondary' : 'ghost'}
                aria-pressed={active}
                data-testid={`queue-view-${viewId}`}
                onClick={() => onSelectBuiltIn(viewId)}
                className="h-7 px-2.5 text-xs"
              >
                <span>{builtInLabels[viewId]}</span>
                {count > 0 && (
                  <Badge
                    variant={active ? 'primary' : 'neutral'}
                    title={`${count} ${unitLabel}`}
                    className="px-1.5 py-0 font-mono text-[11px]"
                  >
                    {count} {unitLabel}
                  </Badge>
                )}
              </Button>
            )
          })}

          {customViews.map((custom) => {
            const active = activeViewId === custom.id
            return (
              <div
                key={custom.id}
                className={cn(
                  'inline-flex items-center rounded-lg border transition-colors',
                  active
                    ? 'border-[var(--app-primary-border)] bg-[var(--app-primary-soft)]'
                    : 'border-[var(--app-border)] bg-[var(--app-surface-muted)]/40',
                )}
              >
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  aria-pressed={active}
                  data-testid={`queue-custom-view-${custom.id}`}
                  onClick={() => onSelectCustom(custom)}
                  className="h-7 px-2 text-xs rounded-r-none"
                >
                  <Bookmark className="h-3 w-3" aria-hidden="true" />
                  <span>{custom.name}</span>
                </Button>
                <Button
                  type="button"
                  size="iconSm"
                  variant="ghost"
                  aria-label={sv.deleteAria.replace('{name}', custom.name)}
                  data-testid={`delete-custom-view-${custom.id}`}
                  onClick={() => onDeleteCustom(custom)}
                  className="h-7 w-7 rounded-l-none text-[var(--app-fg-muted)] hover:text-[var(--app-danger)]"
                >
                  <Trash2 className="h-3 w-3" aria-hidden="true" />
                </Button>
              </div>
            )
          })}
        </div>

        <Button
          type="button"
          size="sm"
          variant="outline"
          data-testid="open-save-queue-view-btn"
          onClick={() => {
            setSavingOpen((prev) => !prev)
            setNameError(null)
          }}
          className="h-7 px-2.5 text-xs shrink-0"
        >
          <BookmarkPlus className="h-3.5 w-3.5" aria-hidden="true" />
          <span>{sv.saveCurrent}</span>
        </Button>
      </div>

      {savingOpen && (
        <form
          onSubmit={handleSaveSubmit}
          data-testid="save-queue-view-form"
          className="flex flex-wrap items-center gap-2 pt-2 border-t border-[var(--app-border)]/70"
        >
          <div className="flex-1 min-w-[12rem] space-y-1">
            <Input
              value={viewName}
              onChange={(e) => {
                setViewName(e.target.value)
                if (nameError) setNameError(null)
              }}
              placeholder={sv.savePlaceholder}
              aria-label={sv.savePlaceholder}
              aria-invalid={nameError ? true : undefined}
              className="h-8 text-xs"
            />
            {nameError && (
              <p role="alert" className="text-xs text-[var(--app-danger)] m-0">
                {nameError}
              </p>
            )}
          </div>
          <Button type="submit" size="sm" className="h-8 px-3 text-xs" data-testid="confirm-save-queue-view-btn">
            {sv.saveConfirm}
          </Button>
          <Button
            type="button"
            size="iconSm"
            variant="ghost"
            aria-label={t.status.cancel}
            onClick={() => {
              setSavingOpen(false)
              setNameError(null)
            }}
            className="h-8 w-8"
          >
            <X className="h-3.5 w-3.5" aria-hidden="true" />
          </Button>
        </form>
      )}
    </div>
  )
}
