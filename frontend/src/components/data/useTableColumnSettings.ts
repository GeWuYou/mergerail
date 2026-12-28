import {
  useTableColumnSettings as useGKitTableColumnSettings,
  type DataTableColumn,
  type TableColumnSettingItem,
  type TableColumnSettingsController,
  type UseTableColumnSettingsOptions,
} from '@gewuyou/gkit-ui'

export type { DataTableColumn, TableColumnSettingItem, TableColumnSettingsController, UseTableColumnSettingsOptions }

const MERGERAIL_STORAGE_PREFIX = 'mergerail.table-columns.v1.'

export function useTableColumnSettings<T>(
  tableId: string,
  columns: readonly DataTableColumn<T>[],
  options?: UseTableColumnSettingsOptions,
): TableColumnSettingsController<T> {
  return useGKitTableColumnSettings(tableId, columns, {
    storagePrefix: MERGERAIL_STORAGE_PREFIX,
    ...options,
  })
}
