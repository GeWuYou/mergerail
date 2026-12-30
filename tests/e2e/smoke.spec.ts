import path from 'node:path'
import { expect, test } from '@playwright/test'
import {
  collectRawI18nKeys,
  expectNoHorizontalSpill,
  expectNoSeriousAxeViolations,
  RealApiFaults,
} from '../../frontend/node_modules/@gewuyou/gkit-ui/dist/testing/index.js'
import { CONSOLE_ROUTE_PATHS } from '../../frontend/src/app/routeManifest'
import { navigateSpa, signInAsAdmin, signInAsViewer, waitForUiSettled } from './e2e-helpers'
import { startE2EEnvironment, type E2EEnvironment } from './server-harness'

let env: E2EEnvironment

test.beforeAll(async () => {
  env = await startE2EEnvironment()
})

test.afterAll(async () => {
  await env?.stop()
})

test.describe('MergeRail real-backend Chromium smoke suite', () => {
  test('1. AuthGate collapsible token form toggles cleanly and admin login succeeds with zero errors', async ({
    page,
  }) => {
    const consoleErrors: string[] = []
    const pageErrors: string[] = []
    page.on('console', (msg) => {
      if (msg.type() === 'error') consoleErrors.push(msg.text())
    })
    page.on('pageerror', (err) => pageErrors.push(err.message))

    await page.goto(env.baseURL, { waitUntil: 'domcontentloaded' })

    const collapsible = page.getByTestId('auth-token-collapsible')
    const toggleBtn = page.getByRole('button', { name: /MERGERAIL_ADMIN_TOKEN/ })
    await expect(toggleBtn).toHaveAttribute('aria-expanded', 'false')
    await expect(collapsible).toHaveAttribute('data-open', 'false')

    // Expand -> Collapse -> Expand
    await toggleBtn.click()
    await expect(toggleBtn).toHaveAttribute('aria-expanded', 'true')
    await expect(collapsible).toHaveAttribute('data-open', 'true')

    await toggleBtn.click()
    await expect(toggleBtn).toHaveAttribute('aria-expanded', 'false')
    await expect(collapsible).toHaveAttribute('data-open', 'false')

    await toggleBtn.click()
    await expect(toggleBtn).toHaveAttribute('aria-expanded', 'true')
    await expect(collapsible).toHaveAttribute('data-open', 'true')

    // Ignore expected pre-login unauthenticated session probe (401); assert zero errors during/after sign-in.
    consoleErrors.length = 0

    await page.locator('#admin-token-input').fill(env.adminToken)
    await page.locator('form button[type="submit"]').click()

    await expect(page.getByTestId('realtime-status-badge')).toBeVisible()
    await expect(page.getByTestId('realtime-status-badge')).toHaveAttribute('data-status', 'connected')
    expect(consoleErrors).toEqual([])
    expect(pageErrors).toEqual([])
  })

  test('2. Realtime SSE connects globally and zero generic Refresh buttons exist on / and /queues', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    for (const route of ['/', '/queues']) {
      await page.goto(`${env.baseURL}${route}`, { waitUntil: 'domcontentloaded' })
      await expect(page.getByTestId('realtime-status-badge')).toHaveAttribute('data-status', 'connected')

      const genericRefreshButtons = await page
        .getByRole('button', { name: /^(立即刷新|Refresh)$/ })
        .count()
      expect(genericRefreshButtons, `Unexpected generic Refresh button on ${route}`).toBe(0)
    }
  })

  test('3. /repos P0 zero-loop regression lock: GET /api/v1/repos fires at most once over 3s while SSE is connected', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    let repoFetchCount = 0
    page.on('request', (req) => {
      const url = new URL(req.url())
      if (req.method() === 'GET' && url.pathname === '/api/v1/repos') {
        repoFetchCount += 1
      }
    })

    await page.goto(`${env.baseURL}/repos`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByTestId('realtime-status-badge')).toHaveAttribute('data-status', 'connected')
    await expect(page.getByRole('button', { name: /Sync from Forge|同步托管平台/ })).toBeVisible()
    await expect(page.locator('table').getByText('acme/demo-app')).toBeVisible()

    // Hold page open for 3 full seconds while SSE stays connected — must not loop!
    await page.waitForTimeout(3_000)
    expect(repoFetchCount).toBeLessThanOrEqual(1)
  })

  test('4. /events vs /audit separation, admin audit metadata collapsible, and viewer 403 RBAC', async ({
    page,
    request,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    // /events must never contain _system records or raw snake_case kinds.
    await page.goto(`${env.baseURL}/events`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByTestId('realtime-status-badge')).toHaveAttribute('data-status', 'connected')
    const eventsText = await page.locator('main').innerText()
    expect(eventsText).not.toContain('_system')
    expect(eventsText).not.toMatch(/\bauth\.admin_token_login\b|\bapi_token_created\b/)

    // /audit shows admin login audit entry with IP & Request ID and expandable AppCollapsible metadata.
    await page.goto(`${env.baseURL}/audit`, { waitUntil: 'domcontentloaded' })
    await expect(page.locator('main')).toContainText('127.0.0.1')

    const desktopTable = page.locator('table')
    const firstMetaBtn = desktopTable.getByRole('button', { name: /Show metadata|展开元数据/ }).first()
    await expect(firstMetaBtn).toBeVisible()
    const controlsId = await firstMetaBtn.getAttribute('aria-controls')
    expect(controlsId).toBeTruthy()
    const metaToggle = desktopTable.locator(`button[aria-controls="${controlsId}"]`)
    const metaCollapsible = page.locator(`[id="${controlsId}"]`)
    await expect(metaToggle).toHaveAttribute('aria-expanded', 'false')
    await expect(metaCollapsible).toHaveAttribute('data-open', 'false')

    await metaToggle.click()
    await expect(metaToggle).toHaveAttribute('aria-expanded', 'true')
    await expect(metaCollapsible).toHaveAttribute('data-open', 'true')

    await metaToggle.click()
    await expect(metaToggle).toHaveAttribute('aria-expanded', 'false')
    await expect(metaCollapsible).toHaveAttribute('data-open', 'false')

    // Viewer-role service token must receive HTTP 403 on /api/v1/audit-logs.
    const viewerResp = await request.get(`${env.baseURL}/api/v1/audit-logs`, {
      headers: { Authorization: `Bearer ${env.viewerToken}` },
    })
    expect(viewerResp.status()).toBe(403)
  })

  test('5. /access?tab=tokens quickstart collapsible transitions data-open, aria-expanded, and inert cleanly', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    await page.goto(`${env.baseURL}/access?tab=tokens`, { waitUntil: 'domcontentloaded' })
    const toggle = page.getByTestId('quickstart-collapse-toggle')
    const body = page.getByTestId('quickstart-body-collapsible')
    await expect(toggle).toBeVisible()

    const initialOpen = (await body.getAttribute('data-open')) === 'true'
    await expect(toggle).toHaveAttribute('aria-expanded', String(initialOpen))
    if (initialOpen) {
      await expect(body).not.toHaveAttribute('inert', '')
    } else {
      await expect(body).toHaveAttribute('inert', '')
    }

    // Toggle to opposite state
    await toggle.click()
    const flipped = !initialOpen
    await expect(toggle).toHaveAttribute('aria-expanded', String(flipped))
    await expect(body).toHaveAttribute('data-open', String(flipped))
    if (flipped) {
      await expect(body).not.toHaveAttribute('inert', '')
    } else {
      await expect(body).toHaveAttribute('inert', '')
    }

    // Toggle back to initial state
    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-expanded', String(initialOpen))
    await expect(body).toHaveAttribute('data-open', String(initialOpen))
    if (initialOpen) {
      await expect(body).not.toHaveAttribute('inert', '')
    } else {
      await expect(body).toHaveAttribute('inert', '')
    }
  })

  test('6. Responsive zero-overflow (360/390/768/1024/1440), shell ergonomics, RBAC matrix, and WCAG 2.2 AA across routes', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    const routes = CONSOLE_ROUTE_PATHS
    expect(routes).toHaveLength(8)
    const viewports = [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 768, height: 1024 },
      { width: 1024, height: 768 },
      { width: 1440, height: 900 },
    ]

    for (const vp of viewports) {
      await page.setViewportSize(vp)
      for (const route of routes) {
        await navigateSpa(page, route)
        await waitForUiSettled(page, route)
        await expectNoHorizontalSpill(page, {
          tolerancePx: 2,
          containerSelectors: ['main'],
        })
        const metrics = await page.evaluate(() => ({
          scrollHeight: document.documentElement.scrollHeight,
          innerHeight: window.innerHeight,
          htmlOverflowY: getComputedStyle(document.documentElement).overflowY,
          bodyOverflowY: getComputedStyle(document.body).overflowY,
        }))
        expect(
          metrics.htmlOverflowY,
          `html overflowY must stay hidden on ${route} at ${vp.width}x${vp.height}`,
        ).toBe('hidden')
        expect(
          metrics.bodyOverflowY,
          `body overflowY must stay hidden on ${route} at ${vp.width}x${vp.height}`,
        ).toBe('hidden')
        expect(
          metrics.scrollHeight,
          `Root vertical overflow on ${route} at ${vp.width}x${vp.height} (scrollHeight=${metrics.scrollHeight}, innerHeight=${metrics.innerHeight})`,
        ).toBeLessThanOrEqual(metrics.innerHeight + 1)
      }
    }

    // Mobile (390x844): verify app-style bottom tab bar, open & close More bottom sheet, inline preferences & bot status, zero overflow.
    await page.setViewportSize({ width: 390, height: 844 })
    await navigateSpa(page, '/')
    await waitForUiSettled(page, '/')
    await expect(page.locator('aside')).toBeHidden()
    const moreBtn = page.getByRole('button', { name: /^(More|更多)$/ })
    await expect(moreBtn).toBeVisible()
    await moreBtn.click()
    const moreSheet = page.getByRole('dialog')
    await expect(moreSheet).toBeVisible()
    await expect(moreSheet.getByRole('group', { name: /Accent Color|主题配色/ })).toBeVisible()
    await expect(moreSheet.getByRole('group', { name: /Language|切换语言/ })).toBeVisible()
    await expect(moreSheet.getByText(/^(Live|生产运行中|Dry-Run|演练模式)$/)).toBeVisible()
    const sheetOverflow = await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)
    expect(sheetOverflow).toBe(true)
    await page.keyboard.press('Escape')
    await expect(moreSheet).toBeHidden()

    // Tablet (768x1024): verify persistent 72px tablet icon-rail is visible without opening mobile drawer.
    await page.setViewportSize({ width: 768, height: 1024 })
    await waitForUiSettled(page, '/')
    const rail = page.locator('aside')
    await expect(rail).toBeVisible()
    const railBox = await rail.boundingBox()
    expect(railBox?.width ?? 0).toBeGreaterThanOrEqual(68)
    expect(railBox?.width ?? 0).toBeLessThanOrEqual(76)

    // Desktop (1440x900): verify default-ON WorkspaceTabBar, tab opening on navigation, and Personalization toggle.
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.evaluate(() => {
      window.localStorage.setItem('mq_locale', 'zh-CN')
    })
    await page.goto(`${env.baseURL}/`, { waitUntil: 'domcontentloaded' })
    await waitForUiSettled(page, '/')
    const tabBar = page.getByTestId('workspace-tab-bar')
    await expect(tabBar).toBeVisible()
    await expect(tabBar.locator('[data-workspace-tab="dashboard"]')).toBeVisible()

    await navigateSpa(page, '/queues')
    await waitForUiSettled(page, '/queues')
    await expect(tabBar.locator('[data-workspace-tab="queues"]')).toBeVisible()

    // Toggle Page Tabs OFF -> ON via Personalization (AppearanceMenu)
    await page.getByRole('button', { name: /个性化|Personalization/ }).click()
    const pageTabsSwitch = page.locator('#appearance-page-tabs-switch')
    await expect(pageTabsSwitch).toBeVisible()
    await pageTabsSwitch.click()
    await expect(tabBar).toBeHidden()
    await pageTabsSwitch.click()
    await expect(tabBar).toBeVisible()
    await page.keyboard.press('Escape')

    // Verify KPI popovers on /
    await navigateSpa(page, '/')
    await waitForUiSettled(page, '/')
    const kpiCards = page.locator('[data-testid^="kpi-card-"]')
    await expect(kpiCards).toHaveCount(8)
    for (let i = 0; i < 8; i += 1) {
      await expect(kpiCards.nth(i).locator('dd')).toHaveCount(1)
    }
    await kpiCards.first().locator('button').click()
    await expect(page.getByTestId('kpi-popover-auto_merged')).toBeVisible()
    await page.keyboard.press('Escape')

    // Verify /policies bounded select, zh-CN naming localization, and sticky save bar on switch toggle.
    await navigateSpa(page, '/policies')
    await waitForUiSettled(page, '/policies')
    const presetSelect = page.getByRole('combobox', { name: /模板预设/ })
    await expect(presetSelect).toBeVisible()
    const presetBox = await presetSelect.boundingBox()
    expect(presetBox?.width ?? 0).toBeLessThanOrEqual(360)
    await expect(page.locator('main')).not.toContainText('Clear MergeRail prefix')
    await page.getByTestId('naming-preset-help').click()
    await expect(page.getByTestId('naming-preset-compare-popover')).toBeVisible()
    await page.keyboard.press('Escape')

    const policySwitch = page.locator('#policy-cancel-queued')
    await expect(policySwitch).toBeVisible()
    await policySwitch.click()
    const saveBar = page.locator('main [role="region"]').filter({ hasText: /保存全局策略|Save Global Policy/ })
    await expect(saveBar).toBeVisible()
    await saveBar.getByRole('button', { name: /重置|Reset/ }).click()
    await expect(saveBar).toBeHidden()

    // Verify /access Role Permissions Matrix dialog renders live roles & capabilities cleanly.
    await navigateSpa(page, '/access')
    await waitForUiSettled(page, '/access')
    await page.getByTestId('open-role-matrix-btn').click()
    const matrixDialog = page.getByTestId('role-permissions-dialog')
    await expect(matrixDialog).toBeVisible()
    await expect(matrixDialog.getByTestId('matrix-role-col-viewer')).toBeVisible()
    await expect(matrixDialog.getByTestId('matrix-role-col-operator')).toBeVisible()
    await expect(matrixDialog.getByTestId('matrix-role-col-admin')).toBeVisible()
    await expect(matrixDialog).toContainText('dashboard.read')
    await expect(matrixDialog).toContainText('users.manage')
    await page.keyboard.press('Escape')
    await expect(matrixDialog).toBeHidden()

    // Favicon zero-flicker & document.title regression lock: single HTTP SVG favicon stays dark-sakura across all routes.
    await page.evaluate(() => {
      window.localStorage.setItem('mq_theme', 'dark')
      window.localStorage.setItem('mq_accent', 'sakura')
    })
    await page.goto(`${env.baseURL}/`, { waitUntil: 'domcontentloaded' })
    await waitForUiSettled(page, '/')
    const faviconResp = await page.request.get(`${env.baseURL}/favicons/dark-sakura.svg`)
    expect(faviconResp.status()).toBe(200)
    expect(faviconResp.headers()['content-type']).toContain('image/svg+xml')
    for (const route of routes) {
      await navigateSpa(page, route)
      await waitForUiSettled(page, route)
      const iconState = await page.evaluate(() => {
        const icons = Array.from(
          document.head.querySelectorAll<HTMLLinkElement>('link[rel*="icon"]:not([rel="apple-touch-icon"])'),
        )
        return {
          count: icons.length,
          href: icons[0]?.getAttribute('href') ?? '',
          title: document.title,
        }
      })
      expect(iconState.count, `Expected single icon link on ${route}`).toBe(1)
      expect(iconState.href, `Favicon drifted on ${route}`).toBe('/favicons/dark-sakura.svg')
      expect(iconState.title, `document.title missing brand on ${route}`).toContain('MergeRail')
      expect(iconState.title, `document.title should include page label on ${route}`).not.toBe('MergeRail')
    }
  })

  test('7. WCAG 2.2 AA accessibility across mobile (360), tablet (768), and desktop (1440 Light & Dark)', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    const routes = CONSOLE_ROUTE_PATHS
    expect(routes).toHaveLength(8)

    // WCAG 2.2 AA Axe audit at mobile (360x800) & tablet (768x1024) on representative routes.
    const wcagTags = ['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'] as const
    const representativeRoutes = ['/', '/queues', '/policies', '/access']
    for (const vp of [
      { width: 360, height: 800 },
      { width: 768, height: 1024 },
    ]) {
      await page.setViewportSize(vp)
      for (const route of representativeRoutes) {
        await navigateSpa(page, route)
        await waitForUiSettled(page, route)
        await expectNoSeriousAxeViolations(page, { waitForAnimations: true, tags: wcagTags })
      }
    }

    // WCAG 2.2 AA Axe audit in BOTH Light and Dark themes on all 8 main routes at 1440x900.
    await page.setViewportSize({ width: 1440, height: 900 })
    for (const theme of ['light', 'dark'] as const) {
      await page.evaluate((nextTheme) => {
        window.localStorage.setItem('mq_theme', nextTheme)
      }, theme)
      await page.goto(`${env.baseURL}/`, { waitUntil: 'domcontentloaded' })
      await waitForUiSettled(page, '/')

      for (const route of routes) {
        if (route !== '/') {
          await navigateSpa(page, route)
          await waitForUiSettled(page, route)
        }

        await expectNoSeriousAxeViolations(page, { waitForAnimations: true, tags: wcagTags })
      }
    }
  })

  test('8. Seeded scenario renders ECharts analytics, active train + bisect + depends_on queue, history, and webhook diagnostics', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)
    await page.setViewportSize({ width: 1440, height: 900 })
    await navigateSpa(page, '/')
    await waitForUiSettled(page, '/')

    // Seeded analytics render real ECharts SVG instances and non-zero auto-merged KPI
    await expect(page.locator('main [role="region"] svg').first()).toBeVisible()
    await expect(page.getByTestId('kpi-card-auto_merged')).toContainText('3')

    // Webhook-signature alert routes to /settings?section=diagnostics and displays seeded deliveries
    const diagAlertLink = page.getByRole('link', { name: /Open Diagnostics|查看连接诊断/ })
    await expect(diagAlertLink).toHaveAttribute('href', '/settings?section=diagnostics')
    await diagAlertLink.click()
    await waitForUiSettled(page, '/settings')
    await expect(page.locator('main')).toContainText(/Invalid signature|签名无效/)
    await expect(page.locator('main')).toContainText('HMAC-SHA256 mismatch')

    // Ejection breakdown category drills down to /queues?tab=history&state=EJECTED&category=...
    await navigateSpa(page, '/')
    await waitForUiSettled(page, '/')
    await page.getByRole('button', { name: /CI Check Failed|CI 检查失败/ }).click()
    await waitForUiSettled(page, '/queues')
    await expect.poll(() => new URL(page.url()).searchParams.get('tab')).toBe('history')
    await expect.poll(() => new URL(page.url()).searchParams.get('category')).toBe('ci_failed')
    await expect(page.locator('main')).toContainText('#304')

    // Live Queues renders active train slots (including BUILDING stepper), bisect candidate, and depends_on PR #405
    await navigateSpa(page, '/queues')
    await waitForUiSettled(page, '/queues')
    await expect(page.locator('main')).toContainText('acme/demo-app')
    await expect(page.locator('main')).toContainText('#405')
    await expect(page.locator('main')).toContainText('#401')
    await expect(page.getByTestId('queue-pos-405')).toBeVisible()
    await expect(page.getByLabel(/Pipeline state: Build|流水线阶段：构建/)).toBeVisible()
  })

  test('9. Viewer browser session displays read-only banner, hides mutating controls, and blocks admin routes', async ({
    browser,
  }) => {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } })
    const page = await context.newPage()
    try {
      await signInAsViewer(context, page, env.baseURL, env.viewerRefreshToken)
      await waitForUiSettled(page, '/')

      await expect(page.getByTestId('viewer-readonly-banner')).toBeVisible()
      await expect(page.getByRole('button', { name: /Reconcile All|全仓对账/ })).toHaveCount(0)
      await expect(page.getByRole('button', { name: /Pause Engine|暂停引擎/ })).toHaveCount(0)

      await navigateSpa(page, '/queues')
      await waitForUiSettled(page, '/queues')
      await expect(page.getByTestId('viewer-readonly-banner')).toBeVisible()
      await expect(page.getByRole('button', { name: /Reconcile|对账/ })).toHaveCount(0)
      await expect(page.getByRole('button', { name: /Abort & Split|拆批回退串行/ })).toHaveCount(0)
      await expect(page.getByRole('button', { name: /Promote|置顶优先/ })).toHaveCount(0)

      await navigateSpa(page, '/audit')
      await waitForUiSettled(page, '/audit')
      await expect(page.getByTestId('security-audit-access-denied')).toBeVisible()

      await navigateSpa(page, '/settings')
      await waitForUiSettled(page, '/settings')
      await expect(page.getByTestId('settings-access-denied')).toBeVisible()
    } finally {
      await context.close()
    }
  })

  test('10. History table UUIDv7 batch badge never overlaps duration column and missing static assets return 404', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)
    await page.setViewportSize({ width: 1280, height: 900 })

    // Verify SPA caching headers & strict 404 on missing hashed chunks (never 200 text/html).
    const htmlRes = await page.request.get(`${env.baseURL}/queues?tab=history`)
    expect(htmlRes.status()).toBe(200)
    expect(htmlRes.headers()['cache-control']).toBe('no-cache')
    expect(htmlRes.headers()['etag']).toBeTruthy()

    const missingAssetRes = await page.request.get(`${env.baseURL}/assets/stale-deleted-chunk.js`)
    expect(missingAssetRes.status()).toBe(404)
    expect(missingAssetRes.headers()['cache-control']).toBe('no-store')

    // Mock a queue history row carrying a full 36-char UUIDv7 batch_id to verify zero column bleed.
    const longBatchId = '01a2c107-d00d-705c-b4a7-085caa4c75bf'
    await page.route('**/api/v1/queues/history**', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          total: 1,
          items: [
            {
              id: 'hist-uuidv7-1',
              repo_full_name: 'acme/long-repository-service',
              pr_number: 961,
              title: 'fix(demo,balance,docs): harden batch badge column clipping regression check',
              author: 'developer',
              head_sha: '655af2c1234567890',
              state: 'MERGED',
              merged_by_queue: true,
              batch_id: longBatchId,
              lead_time_sec: 915,
              wait_time_sec: 380,
              ci_time_sec: 534,
              branch_update_count: 0,
              completed_at: new Date().toISOString(),
            },
          ],
        }),
      })
    })

    await navigateSpa(page, '/queues?tab=history')
    await waitForUiSettled(page, '/queues')

    const badge = page.getByTestId('history-batch-badge-961')
    await expect(badge).toBeVisible()
    await expect(badge).toContainText('B-01a2c107…75bf')
    await expect(badge).toHaveAttribute('title', `B-${longBatchId}`)

    const resultCell = badge.locator('xpath=ancestor::td[1]')
    const durationCell = resultCell.locator('xpath=following-sibling::td[1]')
    const [badgeBox, resultBox, durationBox] = await Promise.all([
      badge.boundingBox(),
      resultCell.boundingBox(),
      durationCell.boundingBox(),
    ])
    expect(badgeBox).not.toBeNull()
    expect(resultBox).not.toBeNull()
    expect(durationBox).not.toBeNull()
    expect(badgeBox!.x + badgeBox!.width).toBeLessThanOrEqual(resultBox!.x + resultBox!.width + 1)
    expect(badgeBox!.x + badgeBox!.width).toBeLessThanOrEqual(durationBox!.x + 1)
  })

  test('11. Tablet expanded sidebar, QueueItemDrawer diagnostics, and RevertCommitDialog merge_commit_sha fallback', async ({
    page,
  }) => {
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    // 1. Tablet (768x1024): expanding sidebar reveals full MergeRail brand text & bot footer without horizontal overflow.
    await page.setViewportSize({ width: 768, height: 1024 })
    await navigateSpa(page, '/')
    await waitForUiSettled(page, '/')
    const sidebar = page.locator('aside')
    await expect(sidebar).toBeVisible()
    const expandBtn = page.getByRole('button', { name: /Expand sidebar|展开侧边栏|Toggle sidebar|切换侧边栏/ }).first()
    await expandBtn.click()
    await expect(sidebar).toContainText('MergeRail')
    const expandedBox = await sidebar.boundingBox()
    expect(expandedBox?.width ?? 0).toBeGreaterThanOrEqual(220)
    const tabletOverflow = await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)
    expect(tabletOverflow).toBe(true)

    // 2. Desktop (1440x900): open QueueItemDrawer on seeded live PR #405 and verify diagnostic metadata + footer controls.
    await page.setViewportSize({ width: 1440, height: 900 })
    await navigateSpa(page, '/queues')
    await waitForUiSettled(page, '/queues')
    const inspectBtn = page.getByRole('button', { name: /Inspect|详情/ }).first()
    await expect(inspectBtn).toBeVisible()
    await inspectBtn.click()
    const drawerBody = page.getByTestId('queue-item-drawer-body')
    await expect(drawerBody).toBeVisible()
    await expect(drawerBody.getByTestId('diagnostic-metadata-list')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(drawerBody).toBeHidden()

    // 3. History RevertCommitDialog: with merge_commit_sha -> ConfirmDialog; without merge_commit_sha -> RepoRevertCommitDialog pre-filled with PR#.
    await page.route('**/api/v1/queues/history**', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          total: 2,
          items: [
            {
              id: 'hist-with-merge-sha',
              repo_full_name: 'acme/demo-app',
              pr_number: 801,
              base_branch: 'main',
              head_branch: 'feat/with-sha',
              head_sha: '11111111aaaa',
              merge_commit_sha: '22222222bbbb',
              title: 'feat: recorded merge sha',
              state: 'MERGED',
              merged_by_queue: true,
              branch_update_count: 0,
              enqueued_at: new Date().toISOString(),
              completed_at: new Date().toISOString(),
            },
            {
              id: 'hist-legacy-no-merge-sha',
              repo_full_name: 'acme/demo-app',
              pr_number: 802,
              base_branch: 'main',
              head_branch: 'feat/legacy',
              head_sha: '33333333cccc',
              merge_commit_sha: '',
              title: 'feat: legacy external merge',
              state: 'MERGED',
              merged_by_queue: false,
              branch_update_count: 0,
              enqueued_at: new Date().toISOString(),
              completed_at: new Date().toISOString(),
            },
          ],
        }),
      })
    })

    await navigateSpa(page, '/queues?tab=history')
    await waitForUiSettled(page, '/queues')

    await page.getByTestId('revert-pr-801').click()
    const confirmDlg = page.getByRole('alertdialog')
    await expect(confirmDlg).toBeVisible()
    await expect(confirmDlg).toContainText('2222222')
    await page.keyboard.press('Escape')
    await expect(confirmDlg).toBeHidden()

    await page.getByTestId('revert-pr-802').click()
    const manualDlg = page.getByTestId('repo-revert-commit-dialog')
    await expect(manualDlg).toBeVisible()
    await expect(manualDlg.getByTestId('revert-missing-sha-notice')).toBeVisible()
    await expect(manualDlg.locator('#revert-pr-number')).toHaveValue('802')
    await page.keyboard.press('Escape')
    await expect(manualDlg).toBeHidden()
  })

  test('12. Wave 3 personal UX: My PRs & live search, unified train strip, Enqueue/Priority modals, Select-All smart dock, and Quarantine editor', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    await navigateSpa(page, '/queues')
    await waitForUiSettled(page, '/queues')

    // 1. GKit AppSavedViewsBar with "My PRs" built-in view + PR#/branch live queue search
    const viewsBar = page.getByTestId('queue-saved-views-bar')
    await expect(viewsBar).toBeVisible()
    await expect(viewsBar.getByTestId('queue-saved-views-bar-view-mine')).toBeVisible()

    const searchInput = page.getByLabel(/Search repo, pool, #PR|搜索仓库/)
    await searchInput.fill('feat/dependent-pr')
    await expect(page.getByText('feat: follow-up dependent change')).toBeVisible()
    await searchInput.fill('')

    // 2. Unified Train Strip with expandable batch detail (no duplicate activeBatches cards)
    const trainStrip = page.getByTestId('speculative-train-graph')
    await expect(trainStrip).toBeVisible()
    const slot0Toggle = page.getByTestId('train-slot-toggle-0195b4e2-3d9a-7200-8000-000000000001')
    await slot0Toggle.click()
    await expect(page.getByTestId('train-slot-detail-0195b4e2-3d9a-7200-8000-000000000001')).toBeVisible()

    // 3. Per-repo Select-All Waiting checkbox + smart-disabled Unhold on unheld item #405
    await page.getByTestId('select-all-waiting-acme/demo-app').click()
    const dock = page.getByTestId('live-queue-bulk-dock')
    await expect(dock).toBeVisible()
    await expect(dock.getByRole('button', { name: /^(Hold|批量挂起)$/ })).toBeEnabled()
    await expect(dock.getByRole('button', { name: /^(Unhold|批量解挂)$/ })).toBeDisabled()
    await page.getByTestId('select-all-waiting-acme/demo-app').click()
    await expect(dock).toBeHidden()

    // 4. Manual Enqueue PR modal + Priority Weight Quick-Adjust dialog
    await page.getByTestId('repo-enqueue-btn-acme/demo-app').click()
    const enqueueDlg = page.getByTestId('enqueue-pr-dialog')
    await expect(enqueueDlg).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(enqueueDlg).toBeHidden()

    await page.getByTestId('adjust-priority-btn-405').click()
    const prioDlg = page.getByTestId('priority-weight-dialog')
    await expect(prioDlg).toBeVisible()
    await prioDlg.getByTestId('priority-preset-high').click()
    await expect(prioDlg.locator('#priority-weight-input')).toHaveValue('10')
    await page.keyboard.press('Escape')
    await expect(prioDlg).toBeHidden()

    // 5. Flaky Check Quarantine Editor inside Global Policy Advanced section
    await navigateSpa(page, '/policies')
    await waitForUiSettled(page, '/policies')
    await page.getByTestId('toggle-advanced-policy').click()
    await expect(page.getByTestId('global-quarantine-editor')).toBeVisible()
  })

  test('13. Phase B GKit v0.12 UX: SecurityAudit column scroll & i18n, compact DateTimeRangePicker, tri-state sort, and context menus', async ({
    page,
  }) => {
    const screenshotDir = process.env.MERGERAIL_E2E_SCREENSHOT_DIR || ''
    const capture = async (filename: string) => {
      if (!screenshotDir) return
      await page.screenshot({ path: path.join(screenshotDir, filename), fullPage: false })
    }

    await page.setViewportSize({ width: 1440, height: 900 })
    await signInAsAdmin(page, env.baseURL, env.adminToken)

    const faults = new RealApiFaults(page)
    const faultMonitor = faults.attachToPage()
    try {
      // Force deterministic zh-CN light mode for column labels, i18n placeholder checks, and visual evidence.
      await page.evaluate(() => {
        window.localStorage.setItem('mq_locale', 'zh-CN')
        window.localStorage.setItem('mq_theme', 'light')
      })
      await page.goto(`${env.baseURL}/audit`, { waitUntil: 'domcontentloaded' })
      await waitForUiSettled(page, '/audit')

      // 1. SecurityAuditPage: clean interpolated update & policy summaries + zero raw {version} / {...} placeholders.
      const auditMain = page.locator('main')
      await expect(auditMain).toContainText('触发系统更新（v0.30.0 -> v0.30.1，操作=op-e2e-001）')
      await expect(auditMain).toContainText('更新全局策略至 v1')
      const auditI18nLeaks = await collectRawI18nKeys(page, { rootSelector: 'main' })
      expect(auditI18nLeaks, `Unexpected raw i18n leaks on /audit: ${JSON.stringify(auditI18nLeaks)}`).toEqual([])

      // SecurityAuditPage column settings popover scrolls cleanly to 9th item ("摘要与元数据").
      // Filter to category=system so the interpolated system_update_applied summary is the top row for visual proof.
      await navigateSpa(page, '/audit?category=system')
      await waitForUiSettled(page, '/audit')
      await expect(auditMain).toContainText('触发系统更新（v0.30.0 -> v0.30.1，操作=op-e2e-001）')
      await page.evaluate(() => {
        const tableScroller = document.querySelector('main table')?.closest('[data-radix-scroll-area-viewport]')
        if (tableScroller) tableScroller.scrollLeft = tableScroller.scrollWidth
      })
      await capture('01a-security-audit-summary-interpolated.png')

      const auditColsBtn = page.getByRole('button', { name: /列设置|Columns/ })
      await expect(auditColsBtn).toBeVisible()
      await auditColsBtn.click()
      const colPopover = page.locator('[data-radix-popper-content-wrapper]').filter({ hasText: '摘要与元数据' }).first()
      await expect(colPopover).toBeVisible()
      const colItems = colPopover.locator('ul > li')
      await expect(colItems).toHaveCount(9)
      const ninthItem = colItems.nth(8)
      await expect(ninthItem).toContainText('摘要与元数据')

      const colViewport = colPopover.locator('[data-radix-scroll-area-viewport]').first()
      await colViewport.evaluate((el) => {
        el.scrollTop = el.scrollHeight
      })
      await expect(ninthItem).toBeVisible()
      const [viewportBox, ninthBox] = await Promise.all([colViewport.boundingBox(), ninthItem.boundingBox()])
      expect(viewportBox).not.toBeNull()
      expect(ninthBox).not.toBeNull()
      expect(ninthBox!.y).toBeGreaterThanOrEqual(viewportBox!.y - 2)
      expect(ninthBox!.y + ninthBox!.height).toBeLessThanOrEqual(viewportBox!.y + viewportBox!.height + 2)
      await capture('01-security-audit-column-settings-summary.png')
      await page.keyboard.press('Escape')
      await expect(colPopover).toBeHidden()
      await navigateSpa(page, '/audit')
      await waitForUiSettled(page, '/audit')

      // 2. DateTimeRangePicker compact single-row h-9 trigger (height <= 42px), single popover, preset apply & clear.
      // On /audit at 1440px, AppAdaptiveFilterToolbar may overflow dateRange into the "筛选" compact popover (inline editor, still single popover)
      // or render inline when sidebar is collapsed; test both /audit (overflow or inline) and /events (always inline h-9 trigger).
      const auditTrigger = page.getByTestId('date-time-range-trigger')
      if (await auditTrigger.isVisible()) {
        const box = await auditTrigger.boundingBox()
        expect(box).not.toBeNull()
        expect(box!.height, `DateTimeRangePicker trigger on /audit must be <= 42px, got ${box!.height}`).toBeLessThanOrEqual(42)
        await auditTrigger.click()
      } else {
        const filtersBtn = page.locator('main [role="search"]').getByRole('button', { name: /^筛选|Filters/ }).first()
        await expect(filtersBtn).toBeVisible()
        await filtersBtn.click()
      }
      await expect(page.getByTestId('date-time-range-picker')).toBeVisible()
      await expect(page.locator('[data-radix-popper-content-wrapper]')).toHaveCount(1)
      await page.getByRole('button', { name: '24 小时' }).click()
      await expect.poll(() => Boolean(new URL(page.url()).searchParams.get('since'))).toBe(true)
      await expect.poll(() => Boolean(new URL(page.url()).searchParams.get('until'))).toBe(true)
      await page.keyboard.press('Escape')
      const auditResetBtn = page.locator('main [role="search"]').getByRole('button', { name: /重置|Reset/ }).first()
      if (await auditResetBtn.isVisible()) {
        await auditResetBtn.click()
      } else {
        await navigateSpa(page, '/audit')
      }
      await expect.poll(() => new URL(page.url()).searchParams.get('since')).toBeNull()

      // /events: compact single-row h-9 trigger inline (<= 42px), opens single popover, applies preset cleanly.
      await navigateSpa(page, '/events')
      await waitForUiSettled(page, '/events')
      const eventsTrigger = page.getByTestId('date-time-range-trigger')
      await expect(eventsTrigger).toBeVisible()
      const triggerBox = await eventsTrigger.boundingBox()
      expect(triggerBox).not.toBeNull()
      expect(
        triggerBox!.height,
        `DateTimeRangePicker trigger on /events must be single-row h-9 (<= 42px), got ${triggerBox!.height}`,
      ).toBeLessThanOrEqual(42)
      await capture('02-events-datetime-picker-closed.png')

      await eventsTrigger.click()
      const summaryEl = page.getByTestId('date-time-range-summary')
      await expect(summaryEl).toBeVisible()
      await expect(page.locator('[data-radix-popper-content-wrapper]')).toHaveCount(1)
      await capture('03-events-datetime-picker-open.png')

      await page.getByRole('button', { name: '24 小时' }).click()
      await expect(summaryEl).toBeHidden()
      await expect.poll(() => Boolean(new URL(page.url()).searchParams.get('since'))).toBe(true)
      await expect.poll(() => Boolean(new URL(page.url()).searchParams.get('until'))).toBe(true)

      const clearBtn = page.getByTestId('date-time-range-clear')
      await expect(clearBtn).toBeVisible()
      await clearBtn.click()
      await expect.poll(() => new URL(page.url()).searchParams.get('since')).toBeNull()
      await expect.poll(() => new URL(page.url()).searchParams.get('until')).toBeNull()

      // Check zero raw i18n leaks on /events as well (allowing domain filename config.toml).
      const eventsI18nLeaks = await collectRawI18nKeys(page, {
        rootSelector: 'main',
        allowlist: ['config.toml'],
      })
      expect(eventsI18nLeaks, `Unexpected raw i18n leaks on /events: ${JSON.stringify(eventsI18nLeaks)}`).toEqual([])

      // 3. Tri-state sort cycling & reset to default on /events (server sort) and /repos (client sort).
      const timeTh = page.locator('thead th').filter({ hasText: '时间' }).first()
      const repoTh = page.locator('thead th').filter({ hasText: '仓库' }).first()
      await expect(timeTh).toHaveAttribute('aria-sort', 'descending')
      expect(new URL(page.url()).searchParams.get('sort_by')).toBeNull()

      const repoSortBtn = repoTh.getByRole('button').first()
      await repoSortBtn.click()
      await expect(repoTh).toHaveAttribute('aria-sort', 'ascending')
      await expect.poll(() => new URL(page.url()).searchParams.get('sort_by')).toBe('repo')
      await expect.poll(() => new URL(page.url()).searchParams.get('sort_dir')).toBe('asc')

      await repoSortBtn.click()
      await expect(repoTh).toHaveAttribute('aria-sort', 'descending')
      await expect.poll(() => new URL(page.url()).searchParams.get('sort_dir')).toBe('desc')

      // 3rd click resets sort back to default (time desc, URL sort params cleared).
      await repoSortBtn.click()
      await expect(timeTh).toHaveAttribute('aria-sort', 'descending')
      await expect.poll(() => new URL(page.url()).searchParams.get('sort_by')).toBeNull()
      await expect.poll(() => new URL(page.url()).searchParams.get('sort_dir')).toBeNull()

      // 4. Table row right-click context menu & native text-selection guard on /events.
      const firstRow = page.locator('tbody tr').first()
      await expect(firstRow).toBeVisible()
      await firstRow.click({ button: 'right' })
      const rowMenu = page.locator('[data-slot="context-menu"][role="menu"]')
      await expect(rowMenu).toBeVisible()
      await expect(rowMenu.getByRole('menuitem', { name: '按此仓库筛选' })).toBeVisible()
      await expect(rowMenu.getByRole('menuitem', { name: /复制仓库/ })).toBeVisible()
      await capture('04-events-table-row-context-menu.png')

      await rowMenu.getByRole('menuitem', { name: '按此仓库筛选' }).click()
      await expect(rowMenu).toHaveCount(0)
      await expect.poll(() => Boolean(new URL(page.url()).searchParams.get('repo'))).toBe(true)

      // Native text-selection guard: active text selection suppresses custom context menu so native copy stays intact.
      const guardResult = await page.evaluate(() => {
        const cell = document.querySelector('tbody tr td:nth-child(3)')
        if (!cell) return { hasCell: false, defaultPrevented: true }
        const range = document.createRange()
        range.selectNodeContents(cell)
        const sel = window.getSelection()
        sel?.removeAllRanges()
        sel?.addRange(range)
        const evt = new MouseEvent('contextmenu', { bubbles: true, cancelable: true, button: 2 })
        cell.dispatchEvent(evt)
        const selected = sel?.toString() ?? ''
        sel?.removeAllRanges()
        return { hasCell: true, selectedLength: selected.length, defaultPrevented: evt.defaultPrevented }
      })
      expect(guardResult.hasCell).toBe(true)
      expect(guardResult.defaultPrevented).toBe(false)
      await expect(rowMenu).toHaveCount(0)

      // 5. WorkspaceTabBar right-click context menu + pin survives route revisit + reopen closed tab.
      await navigateSpa(page, '/queues')
      await waitForUiSettled(page, '/queues')
      await navigateSpa(page, '/repos')
      await waitForUiSettled(page, '/repos')

      const tabBar = page.getByTestId('workspace-tab-bar')
      const queuesTab = tabBar.locator('[data-workspace-tab="queues"]')
      await expect(queuesTab).toBeVisible()
      await queuesTab.click({ button: 'right' })
      const tabMenu = page.locator('[data-slot="context-menu"][role="menu"]')
      await expect(tabMenu).toBeVisible()
      await expect(tabMenu.locator('[data-action-key="toggle-pin"]')).toBeVisible()
      await expect(tabMenu.locator('[data-action-key="refresh"]')).toBeVisible()
      await expect(tabMenu.locator('[data-action-key="copy-url"]')).toBeVisible()
      await capture('05-workspace-tabbar-context-menu.png')

      // Pin the Queues tab and verify pin survives navigating away and back to /queues.
      await tabMenu.locator('[data-action-key="toggle-pin"]').click()
      await expect(tabMenu).toHaveCount(0)
      await expect(queuesTab.locator('[data-workbench-tab-pin-indicator]')).toBeVisible()

      await navigateSpa(page, '/queues')
      await waitForUiSettled(page, '/queues')
      await expect(queuesTab.locator('[data-workbench-tab-pin-indicator]')).toBeVisible()

      // Close /repos tab via context menu, then reopen it via context menu.
      const reposTab = tabBar.locator('[data-workspace-tab="repos"]')
      await reposTab.click({ button: 'right' })
      await expect(tabMenu).toBeVisible()
      await tabMenu.locator('[data-action-key="close"]').click()
      await expect(reposTab).toHaveCount(0)

      await queuesTab.click({ button: 'right' })
      await expect(tabMenu).toBeVisible()
      await tabMenu.locator('[data-action-key="reopen-closed"]').click()
      await expect(tabBar.locator('[data-workspace-tab="repos"]')).toBeVisible()

      // Unpin /queues to leave session storage tidy.
      await queuesTab.click({ button: 'right' })
      await expect(tabMenu).toBeVisible()
      await tabMenu.locator('[data-action-key="toggle-pin"]').click()
      await expect(queuesTab.locator('[data-workbench-tab-pin-indicator]')).toHaveCount(0)

      faultMonitor.assertNoUnexpected()
      faults.verify()
    } finally {
      faultMonitor.detach()
    }
  })
})
