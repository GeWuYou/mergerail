import { useMemo, useState } from 'react'
import { AppEChart } from '@gewuyou/gkit-ui/charts'
import { DomainCard, EmptyState, Skeleton } from '@gewuyou/gkit-ui'
import { Clock } from 'lucide-react'
import type { EChartsCoreOption } from 'echarts/core'
import type { AnalyticsSummary } from '@/api/client'
import { useChartPalette } from '@/components/charts/useChartPalette'
import { formatDuration } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function LatencyTrendCard({ summary, isLoading }: { summary?: AnalyticsSummary; isLoading: boolean }) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const palette = useChartPalette()
  const [chartWidth, setChartWidth] = useState(600)
  const isCompact = chartWidth > 0 && chartWidth < 440

  const hasSamples = Boolean(
    summary &&
    ((summary.lead_time_samples ?? 0) > 0 ||
      summary.avg_lead_time_sec != null ||
      summary.avg_wait_time_sec != null ||
      summary.avg_ci_time_sec != null),
  )

  const option = useMemo<EChartsCoreOption>(() => {
    const categories = [t.p1.dashboard.latencyLead, t.p1.dashboard.latencyWait, t.p1.dashboard.latencyCi]
    const avgSeries = [
      Math.round(summary?.avg_lead_time_sec ?? 0),
      Math.round(summary?.avg_wait_time_sec ?? 0),
      Math.round(summary?.avg_ci_time_sec ?? 0),
    ]
    const p50Series = [
      Math.round(summary?.p50_lead_time_sec ?? 0),
      Math.round(summary?.p50_wait_time_sec ?? 0),
      Math.round(summary?.p50_ci_time_sec ?? 0),
    ]
    const p95Series = [
      Math.round(summary?.p95_lead_time_sec ?? 0),
      Math.round(summary?.p95_wait_time_sec ?? 0),
      Math.round(summary?.p95_ci_time_sec ?? 0),
    ]

    return {
      animation: true,
      animationDuration: 280,
      textStyle: { color: palette.fgMuted, fontFamily: palette.fontUi },
      grid: { left: 10, right: 14, top: 38, bottom: 10, outerBoundsMode: 'same' },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        confine: true,
        backgroundColor: palette.surfaceRaised,
        borderColor: palette.border,
        borderWidth: 1,
        textStyle: { color: palette.fg, fontSize: 12, fontFamily: palette.fontUi },
        valueFormatter: (val: unknown) => (typeof val === 'number' ? formatDuration(val) : String(val ?? '—')),
      },
      legend: {
        top: 0,
        right: 0,
        icon: 'roundRect',
        itemWidth: 10,
        itemHeight: 4,
        textStyle: { color: palette.fgMuted, fontSize: isCompact ? 11 : 12 },
      },
      xAxis: {
        type: 'category',
        data: categories,
        axisLine: { lineStyle: { color: palette.border } },
        axisTick: { show: false },
        axisLabel: { color: palette.fgMuted, fontSize: isCompact ? 10 : 11 },
      },
      yAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: palette.border, type: 'dashed' } },
        axisLabel: {
          color: palette.fgFaint,
          fontSize: isCompact ? 10 : 11,
          formatter: (val: number) => formatDuration(val),
        },
      },
      series: [
        {
          name: t.p1.dashboard.latencyAvg,
          type: 'bar',
          barMaxWidth: 26,
          data: avgSeries,
          itemStyle: { color: palette.chartMerged, borderRadius: [4, 4, 0, 0] },
        },
        {
          name: t.p1.dashboard.latencyP50,
          type: 'bar',
          barMaxWidth: 26,
          data: p50Series,
          itemStyle: { color: palette.chartUpdates, borderRadius: [4, 4, 0, 0] },
        },
        {
          name: t.p1.dashboard.latencyP95,
          type: 'bar',
          barMaxWidth: 26,
          data: p95Series,
          itemStyle: { color: palette.chartTimeout, borderRadius: [4, 4, 0, 0] },
        },
      ],
    }
  }, [isCompact, palette, summary, t.p1.dashboard])

  return (
    <DomainCard title={t.p1.dashboard.latencyTitle} description={t.p1.dashboard.latencyDesc} icon={Clock}>
      {isLoading && !summary ? (
        <Skeleton className="h-[220px] w-full rounded-xl" />
      ) : !hasSamples ? (
        <EmptyState icon={Clock} title={t.p1.dashboard.latencyEmpty} />
      ) : (
        <AppEChart
          option={option}
          height={isCompact ? 200 : 230}
          ariaLabel={t.p1.dashboard.latencyTitle}
          onWidthChange={setChartWidth}
        />
      )}
    </DomainCard>
  )
}
