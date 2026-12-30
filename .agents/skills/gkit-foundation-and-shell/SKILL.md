---
name: gkit-foundation-and-shell
description: Use when bootstrapping a React 19 app with @gewuyou/gkit-ui, configuring WorkbenchProviders, Tailwind v4 tokens/styles, workbench shells, tabs, shortcuts, scroll areas, or theme personalization.
---

# GKit Foundation, Shell & Theme

## Mandatory Offline Discovery First

Before building layout chrome, providers, theme controls, or scroll containers, query the exact installed `@gewuyou/gkit-ui` version offline:

```bash
bunx gkit api search "<topic>"
bunx gkit api show <Symbol>
bunx gkit api tokens "<query>"
bunx gkit api recipe app-root-bootstrap
```

## Core Architecture Rules

1. **Single Provider Root (`@gewuyou/gkit-ui/provider`)**
   - Wrap the application root once with `<WorkbenchProviders locale="..." storagePrefix="...">` (composes `WorkbenchUiProvider`, `ShortcutProvider`, `UnsavedChangesProvider`, `ToastProvider`, and `ConfirmDialogProvider`).
   - Never mount nested `<TooltipProvider>` instances inside leaf components.
   - Import CSS in `src/index.css` in order: `@import 'tailwindcss';`, dark `@custom-variant`, `@import '@gewuyou/gkit-ui/tokens.css';`, `@import '@gewuyou/gkit-ui/styles.css';`, and `@source '../node_modules/@gewuyou/gkit-ui/dist';`.

2. **Bounded Viewport Shells & Scroll Ownership (`@gewuyou/gkit-ui/shell`, `@gewuyou/gkit-ui/primitives`)**
   - Use `<AppWorkbenchShell>` for standard operational consoles, `<AppSplitWorkbenchShell>` for canvas/editor workspaces, and `<AppSidePanelTransition>` for collapsible docked side panels.
   - Route every scroll container through `<AppScrollArea>` (pass `viewportClassName` when bounding height) and `<AppHorizontalScroll>` for single-row strips. Never create native `overflow-y-auto` scroll surfaces in pages.
   - Use `useWorkbenchTabs` + `<WorkbenchTabStrip>` for multi-tab navigation; never nest interactive `<button>` inside `<button>`.
   - Use `<AppResponsivePage measure="readable|content|wide|full">` once per top-level route view; never nest page-level `<AppResponsivePage>` inside child sub-routes.

3. **Tokens, Contrast & Scoped Personalization (`@gewuyou/gkit-ui/theme`)**
   - Consume `--app-*` semantic tokens exclusively; never write raw hex/rgb/hsl colors or Tailwind palette classes in feature modules.
   - Use `<AppearanceScope theme="..." accent="..." surface="calibrated" density="...">` for isolated previews or color-critical surfaces without mutating `:root`.
   - Prevent dark-mode FOUC with `viteAppearanceBootstrapPlugin` (`@gewuyou/gkit-ui/vite`) or `createAppearanceBootstrapScript`.

4. **Interaction & Feedback Hygiene (`@gewuyou/gkit-ui/platform`, `@gewuyou/gkit-ui/primitives`)**
   - Use `installPressFeedback` (`[data-app-pressing='true']`); never use CSS `:active` or Tailwind `active:scale-*` on buttons.
   - Use `<AppErrorBoundary>`, `<AppErrorFeedback>`, `<StatusPage>`, `<EmptyState>`, `<AppSkeletonSection>` + `useDeferredPending()`, and `<AppIdentifier>` instead of ad-hoc placeholders or raw ID strings.
