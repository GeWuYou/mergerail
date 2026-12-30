---
name: gkit-forms-and-overlays
description: Use when building dialogs, drawers, confirmations, tooltips, selects, comboboxes, date/datetime range pickers, numeric inputs, schema forms, upload dropzones, or validation feedback with @gewuyou/gkit-ui.
---

# GKit Forms, Inputs & Overlays

## Mandatory Offline Discovery First

Before creating any modal, drawer, picker, select, or form control, inspect exact props from the installed `@gewuyou/gkit-ui` package:

```bash
bunx gkit api search "<topic>"
bunx gkit api show AppFormDialog
bunx gkit api show AppDateTimeRangePicker
bunx gkit api recipe modal-and-form-flow
```

## Core Overlay & Form Rules

1. **Overlays & Confirmations (`@gewuyou/gkit-ui/overlays`)**
   - Use `<AppFormDialog>` for modal forms, `<AppPagedDialog>` for paginated modal lists, `<AppDrawer>` for side panels, and `<ConfirmDialog>` / `useConfirm` / `useConfirmWithReason` for destructive or reason-gated actions.
   - Never use `window.alert`, `window.confirm`, `window.prompt`, raw `<dialog>`, native `popover` attributes, or direct `@radix-ui/react-*` imports in consumer modules — GKit overlays wire `useShortcutBoundary`, focus reveal, and design tokens automatically.
   - Use `<AppActionTooltip>` (pass `consumeEscape` only for pinned help tooltips) or `<Tooltip>` for interactive control descriptions; never set native `title=` attributes on buttons or interactive controls.
   - Use `<AppContentMask>` (unmounts concealed content until reveal) and `<AppSpoilerText>` for spoiler or sensitive-data masking.

2. **Bounded Selects & Pickers (`@gewuyou/gkit-ui/forms`)**
   - Always pass an explicit `layout="compact" | "field" | "inline"` on `<AppSelect>`; never apply `w-full`, `flex-1`, `max-w-full`, or `min(100%, ...)` width overrides.
   - Use `<AppCombobox>` for searchable option lists, `<AppDateRangePicker>` / `<AppDateTimeRangePicker>` for date/datetime ranges (also first-class in `AppAdaptiveFilterToolbar`), `<AppNumericInput>` / `<NumberScrubberInput>` for numbers, and `<AppSchemaForm>` for JSON-schema-driven settings.
   - Use `<AppCheckbox>`, `<AppRadioGroup>`, `<AppSlider>`, `<Switch>`, and `<AppDropzone>` instead of native browser `<input type="checkbox|date|datetime-local|range|file">`.

3. **Accessible Validation & Draft Safety (`@gewuyou/gkit-ui/forms`, `@gewuyou/gkit-ui/hooks`)**
   - Pair fields with `<FormField>` and surface blocking submission errors via `<AppFormValidationFeedback>` so submit buttons are never silently disabled without a visible reason.
   - Keep `AppRefreshActions` direct children clean (buttons only, no wrapper `<div>`s) and mark intentional stretched buttons with `block` or `data-action-layout="block"|"tile"`.
   - Use `useDraftState` + `<AppDraftToolbar>` + `<AppConflictBanner>` + `usePersistedDraft` / `useRegisterUnsavedChanges` for dirty tracking, `pagehide` draft flushing, undo/redo, and conflict resolution.
