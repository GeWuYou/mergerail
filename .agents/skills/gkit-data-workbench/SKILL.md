---
name: gkit-data-workbench
description: Use when building operational lists, tables, adaptive filter toolbars, saved views, pagination, column settings, row actions, batch action bars, CSV/JSON exports, or realtime live-refresh views with @gewuyou/gkit-ui.
---

# GKit Data Workbench & Realtime Lists

## Mandatory Offline Discovery First

Before implementing any table, filter bar, pagination footer, export utility, or live-refresh hook, inspect the exact installed `@gewuyou/gkit-ui` APIs:

```bash
bunx gkit api search "<topic>"
bunx gkit api show AppDataTable
bunx gkit api recipe workbench-table-page
bunx gkit api recipe realtime-live-list
```

## Core Data & List Rules

1. **Standard Workbench List Composition (`@gewuyou/gkit-ui/data`)**
   - Compose list pages with `<AppResponsivePage>` -> `<AppAdaptivePageHeader>` (with `<AppRefreshActions>`) -> `<AppListPanel>` -> `<AppAdaptiveFilterToolbar>` (plus `<AppAppliedFilters>` and optional `<AppSavedViewsBar>`) -> `<AppDataTable>` -> `<AppPagination>` + `<AppFloatingBatchBar>`.
   - Never write raw `<table>` markup or separate mobile-card rendering logic in feature modules; `<AppDataTable>` renders a single responsive branch (table or cards) from one `columns` definition.

2. **Table Features (Do Not Hand-Roll)**
   - **Sorting**: Wire tri-state sorting via `AppDataTable` (`defaultSort`, `onSortModelChange`, `computeNextTableSort`, `sortRowsByAccessor`).
   - **Columns & Persistence**: Use `useTableColumnSettings` + `<AppTableColumnSettings>` for user-configurable visibility, pinning, and reset.
   - **Row Actions & Context Menus**: Use `<AppRowActions>` for single-line tiered table actions, `<AppItemActionsMenu>` for card kebab menus, and `AppDataTable` `rowContextMenu` for right-click / touch long-press actions.
   - **Selection & Bulk Actions**: Use `useDataTableSelection` + `<AppFloatingBatchBar>` / `<AppFloatingBatchDock>`.
   - **Export**: Use `<AppTableExportMenu>` / `exportRowsAsCsv` / `exportRowsAsJson` (includes CSV formula neutralization).

3. **Pagination, Loading & Empty States**
   - Use `<AppPagination>` + `usePageBounds` to clamp out-of-range pages after deletions or refreshes.
   - Guard first-load `<AppSkeletonSection>` / `<Skeleton>` with `useDeferredPending()` to eliminate flicker. Keep existing rows visible during background refreshes instead of collapsing back to skeletons.
   - Replace empty tables with `<EmptyState>` rather than rendering empty headers or invalid pagination.

4. **Realtime & Live Refresh (`@gewuyou/gkit-ui/realtime`)**
   - Use `connectEventStream` / `createEventStream`, `<LiveRefreshProvider>`, `useScopedLiveRefresh`, `useEventStreamInvalidation`, `useAdaptivePollInterval`, and `<AppConnectionStatusBadge>` instead of raw `EventSource` or ad-hoc `setInterval` timers.
