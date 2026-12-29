import { useMemo } from 'react'
import {
  AppDateRangePicker,
  AppFloatingBatchBar,
  AppTimeInput,
  Badge,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  type AdaptiveFilterField,
  type DateRangePreset,
  type DateRangeValue,
} from '@gewuyou/gkit-ui'
import { Download } from 'lucide-react'
import { getMessages, type Locale } from '@/locales'

export function parseIsoDatePart(iso?: string | null): string | null {
  if (!iso) return null
  const m = iso.match(/^(\d{4}-\d{2}-\d{2})/)
  return m ? m[1] : null
}

export function parseIsoTimePart(iso?: string | null, fallback = '00:00'): string {
  if (!iso) return fallback
  const m = iso.match(/T(\d{2}:\d{2})/)
  return m ? m[1] : fallback
}

export function combineIsoUtc(datePart: string | null, timePart: string, isEnd = false): string | null {
  if (!datePart) return null
  const validTime = /^\d{2}:\d{2}$/.test(timePart) ? timePart : isEnd ? '23:59' : '00:00'
  return `${datePart}T${validTime}:${isEnd ? '59' : '00'}Z`
}

function isoDateDaysAgo(days: number): string {
  const d = new Date(Date.now() - days * 86400_000)
  return d.toISOString().slice(0, 10)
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
  const startDate = parseIsoDatePart(sinceIso)
  const endDate = parseIsoDatePart(untilIso)
  const startTime = parseIsoTimePart(sinceIso, '00:00')
  const endTime = parseIsoTimePart(untilIso, '23:59')

  const presets = useMemo<DateRangePreset[]>(() => {
    const today = isoDateDaysAgo(0)
    return [
      { key: '24h', label: t.dashboard.window24h, range: { start: isoDateDaysAgo(1), end: today } },
      { key: '7d', label: t.dashboard.window7d, range: { start: isoDateDaysAgo(7), end: today } },
      { key: '30d', label: t.dashboard.window30d, range: { start: isoDateDaysAgo(30), end: today } },
    ]
  }, [t.dashboard.window24h, t.dashboard.window30d, t.dashboard.window7d])

  const handleRangeChange = (next: DateRangeValue) => {
    onChange({
      since: combineIsoUtc(next.start, startTime, false),
      until: combineIsoUtc(next.end, endTime, true),
    })
  }

  return (
    <div className="flex flex-wrap items-center gap-2 min-w-0">
      <AppDateRangePicker
        value={{ start: startDate, end: endDate }}
        onValueChange={handleRangeChange}
        presets={presets}
        clearable
        placeholder={`${t.p1.dateRangePlaceholder} (UTC)`}
        ariaLabel={`${t.p1.dateRangeAria} (UTC)`}
      />
      {(startDate || endDate) && (
        <Badge variant="neutral" className="font-mono text-[11px] px-1.5 py-0" title={t.p1.dateRangeUtcHint}>
          UTC
        </Badge>
      )}
      {startDate && (
        <AppTimeInput
          value={startTime}
          onValueChange={(nextTime) =>
            onChange({
              since: combineIsoUtc(startDate, nextTime, false),
              until: untilIso || null,
            })
          }
          ariaLabel={`${t.p1.sinceTimeAria} (UTC)`}
          className="h-9"
        />
      )}
      {endDate && (
        <AppTimeInput
          value={endTime}
          onValueChange={(nextTime) =>
            onChange({
              since: sinceIso || null,
              until: combineIsoUtc(endDate, nextTime, true),
            })
          }
          ariaLabel={`${t.p1.untilTimeAria} (UTC)`}
          className="h-9"
        />
      )}
    </div>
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
    estimatedWidth: 240,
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
