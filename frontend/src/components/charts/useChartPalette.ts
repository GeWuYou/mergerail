import { useChartPalette as useGKitChartPalette, type ChartPalette as GKitChartPalette } from '@gewuyou/gkit-ui/charts'

const MERGERAIL_CHART_TOKENS = {
  chartMerged: '--app-chart-merged',
  chartUpdates: '--app-chart-updates',
  chartEjected: '--app-chart-ejected',
  chartSavedCI: '--app-chart-saved-ci',
  chartTimeout: '--app-chart-timeout',
  chartMissing: '--app-chart-missing',
  chartPush: '--app-chart-push',
  chartRejected: '--app-chart-rejected',
  chartNeutral: '--app-chart-neutral',
} as const

export type ChartPalette = GKitChartPalette<typeof MERGERAIL_CHART_TOKENS>

export function useChartPalette(): ChartPalette {
  return useGKitChartPalette({ customTokens: MERGERAIL_CHART_TOKENS })
}
