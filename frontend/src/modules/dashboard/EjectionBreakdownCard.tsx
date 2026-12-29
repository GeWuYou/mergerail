import { useMemo } from 'react'
import { useNavigate } from 'react-router-dom'
import { CheckCircle2, ShieldAlert } from 'lucide-react'
import type { EChartsCoreOption } from 'echarts/core'
import type { EjectCategory, EjectionReasonStat } from '@/api/client'
import { AppErrorFeedback, AppMeter, DomainCard, Skeleton } from '@gewuyou/gkit-ui'
import { AppEChart } from '@gewuyou/gkit-ui/charts'
import { useChartPalette } from '@/components/charts/useChartPalette'
import { getEjectCategoryMeta } from '@/lib/eventMeta'
import { formatNumber, formatPercent } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

interface EjectionBreakdownCardProps {
  reasons: EjectionReasonStat[]
  selectedRepo: string
  isLoading: boolean
  isError?: boolean
  onRetry?: () => void
}

export function EjectionBreakdownCard({
  reasons,
  selectedRepo,
  isLoading,
  isError = false,
  onRetry,
}: EjectionBreakdownCardProps) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const navigate = useNavigate()
  const palette = useChartPalette()

  const total = useMemo(() => reasons.reduce((acc, r) => acc + r.count, 0), [reasons])

  const enriched = useMemo(
    () =>
      reasons.map((r) => {
        const meta = getEjectCategoryMeta(r.category, locale)
        return {
          ...r,
          label: meta.label,
          color: palette[meta.colorKey],
        }
      }),
    [reasons, locale, palette],
  )

  const option = useMemo<EChartsCoreOption>(() => {
    return {
      animation: true,
      animationDuration: 300,
      title: {
        text: formatNumber(total, locale),
        subtext: t.dashboard.ejectionTotalLabel,
        left: 'center',
        top: 'center',
        itemGap: 2,
        textStyle: {
          fontSize: 22,
          fontWeight: 700,
          color: palette.fg,
          fontFamily: palette.fontUi,
        },
        subtextStyle: {
          fontSize: 11,
          color: palette.fgMuted,
          fontFamily: palette.fontUi,
        },
      },
      tooltip: {
        trigger: 'item',
        confine: true,
        backgroundColor: palette.surfaceRaised,
        borderColor: palette.border,
        borderWidth: 1,
        textStyle: { color: palette.fg, fontSize: 12, fontFamily: palette.fontUi },
        extraCssText: `box-shadow: ${palette.shadowFloating}; border-radius: 10px;`,
        formatter: '{b}: <b>{c}</b> ({d}%)',
      },
      series: [
        {
          name: t.dashboard.ejectionTitle,
          type: 'pie',
          radius: ['56%', '82%'],
          center: ['50%', '50%'],
          avoidLabelOverlap: true,
          itemStyle: {
            borderRadius: 6,
            borderColor: palette.surface,
            borderWidth: 2,
          },
          label: { show: false },
          labelLine: { show: false },
          data: enriched.map((item) => ({
            name: item.label,
            value: item.count,
            category: item.category,
            itemStyle: { color: item.color },
          })),
        },
      ],
    }
  }, [enriched, locale, palette, total, t])

  const drillToCategory = (category?: EjectCategory) => {
    const qs = new URLSearchParams({ tab: 'history', state: 'EJECTED' })
    if (selectedRepo) qs.set('repo', selectedRepo)
    if (category) qs.set('category', category)
    navigate(`/queues?${qs.toString()}`)
  }

  return (
    <DomainCard title={t.dashboard.ejectionTitle} description={t.dashboard.ejectionDesc} icon={ShieldAlert}>
      {isError && reasons.length === 0 ? (
        <AppErrorFeedback message={t.status.loadFailed} retryLabel={t.status.retry} onRetry={onRetry} />
      ) : isLoading && reasons.length === 0 ? (
        <Skeleton className="h-[220px] w-full rounded-xl" />
      ) : enriched.length === 0 ? (
        <div className="rounded-xl border border-[var(--app-success-border)] bg-[var(--app-success-soft)]/50 px-4 py-5 flex items-center gap-3">
          <span className="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-[var(--app-surface)] text-[var(--app-success)] border border-[var(--app-success-border)]">
            <CheckCircle2 className="h-4.5 w-4.5" />
          </span>
          <div className="min-w-0">
            <div className="text-sm font-semibold text-[var(--app-fg)]">{t.dashboard.ejectionEmptyTitle}</div>
            <div className="text-xs text-[var(--app-fg-muted)] mt-0.5 leading-relaxed">
              {t.dashboard.ejectionEmptyDesc}
            </div>
          </div>
        </div>
      ) : (
        <div className="grid grid-cols-1 @lg/card:grid-cols-[200px_1fr] @lg/card:items-center @4xl/card:grid-cols-1 gap-4">
          <div className="min-w-0">
            <AppEChart
              option={option}
              height={176}
              ariaLabel={t.dashboard.ejectionTitle}
              onPointClick={(params) => {
                const fromData =
                  params.data && typeof params.data === 'object' && 'category' in params.data
                    ? (params.data as { category?: EjectCategory }).category
                    : undefined
                const fromIdx = typeof params.dataIndex === 'number' ? enriched[params.dataIndex]?.category : undefined
                drillToCategory(fromData ?? fromIdx)
              }}
            />
          </div>
          <ul className="space-y-2 m-0 p-0 list-none min-w-0">
            {enriched.map((item) => (
              <li key={item.category}>
                <button
                  type="button"
                  data-action-layout="tile"
                  onClick={() => drillToCategory(item.category)}
                  className="w-full text-left rounded-lg px-2.5 py-2 hover:bg-[var(--app-surface-hover)] transition-colors cursor-pointer space-y-1.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
                >
                  <div className="flex items-center justify-between gap-2 text-xs">
                    <span className="flex items-center gap-2 min-w-0 font-medium text-[var(--app-fg)]">
                      <span className="h-2.5 w-2.5 rounded-full shrink-0" style={{ backgroundColor: item.color }} />
                      <span className="truncate">{item.label}</span>
                    </span>
                    <span className="tabular-nums text-[var(--app-fg-muted)] shrink-0">
                      <strong className="text-[var(--app-fg)]">{formatNumber(item.count, locale)}</strong> ·{' '}
                      {formatPercent(item.percentage)}
                    </span>
                  </div>
                  <AppMeter
                    value={item.percentage}
                    max={100}
                    ariaLabel={item.label}
                    valueText={formatPercent(item.percentage)}
                    tone={
                      item.category === 'ci_failed' ||
                      item.category === 'conflict' ||
                      item.category === 'merge_rejected'
                        ? 'danger'
                        : item.category === 'ci_timeout' || item.category === 'ci_missing'
                          ? 'warning'
                          : 'default'
                    }
                    size="sm"
                  />
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </DomainCard>
  )
}
