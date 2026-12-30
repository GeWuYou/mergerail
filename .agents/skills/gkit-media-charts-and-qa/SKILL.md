---
name: gkit-media-charts-and-qa
description: Use when building media inspection/comparison canvases, avatar cropping, ECharts visualizations, code/diff editors, ANSI log viewers, timezone formatting, Playwright QA invariants, or running gkit-check / gkit check governance gates.
---

# GKit Media, Charts, Formatting & QA Governance

## Mandatory Offline Discovery First

Before adding visualization, media inspection, formatting helpers, or Playwright QA helpers, query the installed `@gewuyou/gkit-ui` package offline:

```bash
bunx gkit api search "<topic>"
bunx gkit api show AppCompareLightbox
bunx gkit api show AppEChart
bunx gkit api recipe playwright-qa-harness
```

## Core Rules

1. **Media Inspection & Calibrated Backdrops (`@gewuyou/gkit-ui/media`)**
   - Import `@gewuyou/gkit-ui/media/styles.css` in `src/index.css` when using media components.
   - Wrap color-critical inspection canvases in `<AppearanceScope surface="calibrated">` and use `<MediaViewportCanvas>`, `<SplitCurtainCompare>`, `<AppCompareLightbox>`, `<AppBackdropSwitcher>`, `<AppAvatarCropDialog>`, and `<AppMediaFrame>`.

2. **Charts, Code Editors & Logs (`@gewuyou/gkit-ui/charts`, `@gewuyou/gkit-ui/editor`, `@gewuyou/gkit-ui/primitives`)**
   - Lazy-load chart views and render Apache ECharts through `<AppEChart>` + `useChartPalette` + `createTimeSeriesOption` (SVG renderer, reduced-motion aware, automatic theme sync). Keep `echarts` out of the main entry chunk.
   - Use `<AppCodeEditor>`, `<AppTextDiff>`, `<AppCodeBlock>`, `<AppAnsiLogViewer>`, and `<AppMarkdown>` instead of building custom editors, ANSI parsers, or unsafe HTML renderers.

3. **Timezone-Safe Formatting (`@gewuyou/gkit-ui/format`)**
   - Always format dates, relative times, durations, byte sizes, and grapheme-safe text truncation with `formatDateTime`, `formatDateOnly`, `formatTimeOnly`, `formatRelativeTime`, `formatDuration`, `formatElapsedSince`, `formatBytes`, `formatPercent`, `countGraphemes`, `truncateGraphemes`, and `useDisplayTimezone`.
   - Never call bare `.toLocaleString()` / `new Intl.DateTimeFormat()` or hardcode regional timezone names in feature modules.

4. **Playwright QA & Static Governance (`@gewuyou/gkit-ui/testing`, `gkit check`)**
   - Reuse `expectNoSeriousAxeViolations`, `collectRawI18nKeys`, `auditHorizontalSpill`, `auditTouchTargets`, `auditCssTokens`, `skeletonGeometryAudit`, `emptyStateGeometryFindings`, `overlayInsetAudit`, `RealApiFaults`, and `holdApiRequests` in Playwright E2E suites.
   - Run static checks via `bunx gkit check --preset pre-build --config ./gkit.checks.json` and `bunx gkit check --preset post-build --config ./gkit.checks.json` (or `bunx gkit-check`).
   - Keep consumer `AGENTS.md` and `.agents/skills/gkit-*` synchronized with `bunx gkit ai sync` and verify zero drift in CI via `bunx gkit ai sync --check`.
