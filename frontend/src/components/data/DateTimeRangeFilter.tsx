import { useMemo, useState } from 'react'
import {
  AppDateTimeRangePicker,
  AppFloatingBatchBar,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  type AdaptiveFilterField,
  type DateTimeRangePreset,
  type DateTimeRangeTimezoneMode,
  type DateTimeRangeValue,
} from '@gewuyou/gkit-ui'
import { Download } from 'lucide-react'
import { getMessages, type Locale } from '@/locales'

function isoRangeDaysAgo(days: number): { start: string; end: string } {
  const now = new Date()
  const start = new Date(now.getTime() - days * 86400_000)
  return { start: start.toISOString(), end: now.toISOString() }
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

  const presets = useMemo<DateTimeRangePreset[]>(
    () => [
      { key: '24h', label: t.dashboard.window24h, range: { ...isoRangeDaysAgo(1), mode } },
      { key: '7d', label: t.dashboard.window7d, range: { ...isoRangeDaysAgo(7), mode } },
      { key: '30d', label: t.dashboard.window30d, range: { ...isoRangeDaysAgo(30), mode } },
    ],
    [mode, t.dashboard.window24h, t.dashboard.window30d, t.dashboard.window7d],
  )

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

export function ExportMenuButton({
  locale,
  disabled,
  onExportCsv,
  onExportJson,
}: {
  locale: Locale
  disabled?: boolean
  onExportCsv: () => void
  onExportJson: () => void
}) {
  const t = getMessages(locale)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" size="sm" disabled={disabled} data-testid="table-export-btn">
          <Download className="h-3.5 w-3.5" aria-hidden="true" />
          <span>{t.p1.export}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={onExportCsv}>{t.p1.exportCsv}</DropdownMenuItem>
        <DropdownMenuItem onSelect={onExportJson}>{t.p1.exportJson}</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function createDateRangeFilterField({
  sinceIso,
  untilIso,
  locale,
  onChange,
}: {
  sinceIso: string
  untilIso: string
  locale: Locale
  onChange: (next: { since: string | null; until: string | null }) => void
}): AdaptiveFilterField {
  const t = getMessages(locale)
  return {
    key: 'dateRange',
    label: t.p1.dateRangePlaceholder,
    control: 'custom',
    value: sinceIso || untilIso ? `${sinceIso}..${untilIso}` : '',
    defaultValue: '',
    estimatedWidth: 260,
    renderField: () => (
      <DateTimeRangeFilter sinceIso={sinceIso} untilIso={untilIso} locale={locale} onChange={onChange} />
    ),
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
