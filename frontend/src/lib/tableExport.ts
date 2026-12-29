import { useCallback, useEffect, useMemo, useState } from 'react'
import { downloadText, type DataTableRowKey } from '@gewuyou/gkit-ui'

export function useTableSelection<T>() {
  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly T[]>([])
  const clearSelection = useCallback(() => {
    setSelectedKeys([])
    setSelectedRows([])
  }, [])
  const tableSelection = useMemo(
    () => ({
      selectedKeys,
      onSelectionChange: setSelectedKeys,
      onSelectedRowsChange: setSelectedRows,
      preserveOffPage: true,
    }),
    [selectedKeys],
  )
  return { selectedKeys, selectedRows, clearSelection, tableSelection }
}

export interface ExportColumn<T> {
  key: string
  header: string
  value: (row: T) => string | number | boolean | null | undefined
}

function escapeCsvCell(raw: string | number | boolean | null | undefined): string {
  if (raw === null || raw === undefined) return ''
  const str = String(raw)
  if (/[",\n\r]/.test(str)) {
    return `"${str.replace(/"/g, '""')}"`
  }
  return str
}

export function exportRowsAsCsv<T>(filename: string, rows: readonly T[], columns: readonly ExportColumn<T>[]): void {
  const header = columns.map((c) => escapeCsvCell(c.header)).join(',')
  const body = rows.map((row) => columns.map((c) => escapeCsvCell(c.value(row))).join(','))
  const content = [header, ...body].join('\n')
  downloadText(filename.endsWith('.csv') ? filename : `${filename}.csv`, content)
}

export function exportRowsAsJson<T>(filename: string, rows: readonly T[]): void {
  const content = JSON.stringify(rows, null, 2)
  downloadText(filename.endsWith('.json') ? filename : `${filename}.json`, content)
}

export function useDebouncedValue<T>(value: T, delayMs = 250): T {
  const [debounced, setDebounced] = useState(value)
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delayMs)
    return () => window.clearTimeout(timer)
  }, [value, delayMs])
  return debounced
}

export function sortRowsByAccessor<T>(
  rows: readonly T[],
  sort: { key: string; direction: 'asc' | 'desc' } | null | undefined,
  accessors: Record<string, (row: T) => string | number | boolean | null | undefined>,
): T[] {
  if (!sort) return [...rows]
  const getter = accessors[sort.key]
  if (!getter) return [...rows]
  const factor = sort.direction === 'asc' ? 1 : -1
  return [...rows].sort((a, b) => {
    const va = getter(a)
    const vb = getter(b)
    if (va === vb) return 0
    if (va === null || va === undefined || va === '') return 1
    if (vb === null || vb === undefined || vb === '') return -1
    if (typeof va === 'number' && typeof vb === 'number') return (va - vb) * factor
    if (typeof va === 'boolean' && typeof vb === 'boolean') return (Number(va) - Number(vb)) * factor
    return String(va).localeCompare(String(vb), undefined, { numeric: true, sensitivity: 'base' }) * factor
  })
}
