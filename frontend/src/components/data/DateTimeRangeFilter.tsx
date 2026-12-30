import { useMemo, useState } from 'react'
import {
  AppDateTimeRangePicker,
  AppFloatingBatchBar,
  formatDateTimeRangeLabel,
  parseDateTimeRangeFilterValue,
  serializeDateTimeRangeFilterValue,
  type AdaptiveFilterField,
  type DateTimeRangePreset,
  type DateTimeRangeTimezoneMode,
  type DateTimeRangeValue,
} from '@gewuyou/gkit-ui'
import { getMessages, type Locale } from '@/locales'

function isoRangeHoursAgo(hours: number, mode: DateTimeRangeTimezoneMode): DateTimeRangeValue {
  const now = new Date()
  const start = new Date(now.getTime() - hours * 3600_000)
  return { start: start.toISOString(), end: now.toISOString(), mode }
}

function buildDateTimeRangePresets(locale: Locale): DateTimeRangePreset[] {
  const t = getMessages(locale)
  return [
    { key: '1h', label: t.dashboard.window1h, range: (mode) => isoRangeHoursAgo(1, mode) },
    { key: '6h', label: t.dashboard.window6h, range: (mode) => isoRangeHoursAgo(6, mode) },
    { key: '24h', label: t.dashboard.window24h, range: (mode) => isoRangeHoursAgo(24, mode) },
    { key: '7d', label: t.dashboard.window7d, range: (mode) => isoRangeHoursAgo(24 * 7, mode) },
    { key: '30d', label: t.dashboard.window30d, range: (mode) => isoRangeHoursAgo(24 * 30, mode) },
  ]
}

export function parseDateRangeParamValue(raw: string): { since: string | null; until: string | null } {
  const parsed = parseDateTimeRangeFilterValue(raw, 'utc')
  return { since: parsed.start, until: parsed.end }
}

export function DateTimeRangeFilter({
  sinceIso,
  untilIso,
  locale,
  onChange,
}: {
  sinceIso: string
  untilIso: string
  locale: Locale
  onChange: (next: { since: string | null; until: string | null }) => void
}) {
  const t = getMessages(locale)
  const [mode, setMode] = useState<DateTimeRangeTimezoneMode>('utc')
  const presets = useMemo(() => buildDateTimeRangePresets(locale), [locale])

  const handleChange = (next: DateTimeRangeValue) => {
    if (next.mode) setMode(next.mode)
    onChange({
      since: next.start ?? null,
      until: next.end ?? null,
    })
  }

  return (
    <AppDateTimeRangePicker
      value={{ start: sinceIso || null, end: untilIso || null, mode }}
      onValueChange={handleChange}
      defaultMode="utc"
      allowModeToggle
      presets={presets}
      clearable
      ariaLabel={t.p1.dateRangeAria}
    />
  )
}

export function createDateRangeFilterField({
  sinceIso,
  untilIso,
  locale,
}: {
  sinceIso: string
  untilIso: string
  locale: Locale
}): AdaptiveFilterField {
  const t = getMessages(locale)
  const presets = buildDateTimeRangePresets(locale)
  const value = serializeDateTimeRangeFilterValue({
    start: sinceIso || null,
    end: untilIso || null,
    mode: 'utc',
  })

  return {
    key: 'dateRange',
    label: t.p1.dateRangePlaceholder,
    control: 'datetime-range',
    value,
    defaultValue: '',
    placeholder: t.p1.dateRangePlaceholder,
    dateTimePresets: presets,
    defaultTimezoneMode: 'utc',
    allowTimezoneToggle: true,
    estimatedWidth: 260,
    formatValue: (raw) =>
      formatDateTimeRangeLabel(parseDateTimeRangeFilterValue(raw, 'utc'), {
        locale,
        presets,
        includeTimezone: true,
      }),
  }
}

export function ExportBatchBar({
  selectedCount,
  locale,
  onClear,
  onExportJson,
  onExportCsv,
}: {
  selectedCount: number
  locale: Locale
  onClear: () => void
  onExportJson: () => void
  onExportCsv: () => void
}) {
  const t = getMessages(locale)
  return (
    <AppFloatingBatchBar
      visible={selectedCount > 0}
      selectionLabel={t.p1.bulkSelected.replace('{count}', String(selectedCount))}
      onClear={onClear}
      clearLabel={t.p1.bulkClear}
      primaryAction={{ label: t.p1.bulkExportSelected, onClick: onExportJson }}
      secondaryActions={[{ key: 'export-csv', label: t.p1.exportCsv, onClick: onExportCsv }]}
    />
  )
}
