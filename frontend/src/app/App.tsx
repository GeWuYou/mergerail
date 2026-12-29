import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useState,
  type ComponentType,
  type LazyExoticComponent,
  type ReactNode,
} from 'react'
import {
  AppErrorBoundary,
  AppErrorFeedback,
  ConfirmDialog,
  ShortcutProvider,
  ToastProvider,
  UnsavedChangesProvider,
  useDeferredPending,
  useToastQueue,
  WorkbenchUiProvider,
  type UnsavedChangesEntry,
} from '@gewuyou/gkit-ui'
import { QueryClient, QueryClientProvider, useQuery, useQueryClient } from '@tanstack/react-query'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { api, subscribeAuthChange, type AuthStatusResponse } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { AppShell } from '@/components/layout/AppShell'
import { AuthGate } from '@/components/layout/AuthGate'
import { getMessages } from '@/locales'
import { registerToastDispatcher, useUIStore } from '@/stores/uiStore'
import { CONSOLE_ROUTES, type ConsoleRouteId } from './routeManifest'

const DashboardPage = lazy(() =>
  import('@/modules/dashboard/DashboardPage').then((m) => ({ default: m.DashboardPage })),
)
const QueuesPage = lazy(() => import('@/modules/queues/QueuesPage').then((m) => ({ default: m.QueuesPage })))
const PoliciesPage = lazy(() => import('@/modules/policies/PoliciesPage').then((m) => ({ default: m.PoliciesPage })))
const ReposPage = lazy(() => import('@/modules/repos/ReposPage').then((m) => ({ default: m.ReposPage })))
const AuditLogPage = lazy(() => import('@/modules/events/AuditLogPage').then((m) => ({ default: m.AuditLogPage })))
const SecurityAuditPage = lazy(() =>
  import('@/modules/audit/SecurityAuditPage').then((m) => ({ default: m.SecurityAuditPage })),
)
const AccessControlPage = lazy(() =>
  import('@/modules/access/AccessControlPage').then((m) => ({ default: m.AccessControlPage })),
)
const CliAuthorizePage = lazy(() =>
  import('@/modules/access/CliAuthorizePage').then((m) => ({ default: m.CliAuthorizePage })),
)
const SettingsPage = lazy(() => import('@/modules/settings/SettingsPage').then((m) => ({ default: m.SettingsPage })))

const CONSOLE_ROUTE_COMPONENTS: Record<ConsoleRouteId, LazyExoticComponent<ComponentType>> = {
  dashboard: DashboardPage,
  queues: QueuesPage,
  repos: ReposPage,
  policies: PoliciesPage,
  events: AuditLogPage,
  access: AccessControlPage,
  audit: SecurityAuditPage,
  settings: SettingsPage,
}

function ToastBridge() {
  const { toast } = useToastQueue()
  useEffect(() => {
    registerToastDispatcher((kind, text) => {
      toast(kind, text)
    })
    return () => registerToastDispatcher(null)
  }, [toast])
  return null
}

function RouteFallback() {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const showFallback = useDeferredPending(true)

  if (!showFallback) return null

  return (
    <div className="min-h-[16rem] flex items-center justify-center text-sm text-[var(--app-fg-muted)]">
      {t.status.loadingApp}
    </div>
  )
}

function LazyRoute({ children }: { children: ReactNode }) {
  return <Suspense fallback={<RouteFallback />}>{children}</Suspense>
}

function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: 1,
        staleTime: 2000,
      },
    },
  })
}

const defaultQueryClient = createQueryClient()

function AppContent() {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const qc = useQueryClient()
  const {
    data: auth,
    isLoading,
    isError,
    error,
    refetch,
  } = useQuery({
    queryKey: ['auth'],
    queryFn: api.getAuthStatus,
    staleTime: 60_000,
  })

  useEffect(() => {
    return subscribeAuthChange((event) => {
      if (event.type === 'refreshed') {
        qc.setQueryData<AuthStatusResponse>(['auth'], (prev) => ({
          auth_required: event.data.auth_required,
          authenticated: event.data.authenticated,
          oauth_forge_enabled: prev?.oauth_forge_enabled,
          forge_type: prev?.forge_type,
          admin_token_enabled: prev?.admin_token_enabled,
          passkey_enabled: prev?.passkey_enabled,
          passkey_available: prev?.passkey_available,
          user: event.data.user,
          capabilities: event.data.capabilities,
        }))
      } else if (event.type === 'expired' || event.type === 'logout') {
        const prevAuth = qc.getQueryData<AuthStatusResponse>(['auth'])
        if (event.type === 'logout' || prevAuth?.authenticated) {
          qc.clear()
        }
        if (prevAuth) {
          qc.setQueryData<AuthStatusResponse>(['auth'], {
            ...prevAuth,
            authenticated: false,
            user: undefined,
            capabilities: [],
          })
        }
      }
    })
  }, [qc])

  if (isLoading) {
    return (
      <div className="min-h-dvh flex items-center justify-center app-canvas-bg text-sm text-[var(--app-fg-muted)]">
        {t.status.loadingApp}
      </div>
    )
  }

  if (isError && !auth) {
    return (
      <div className="min-h-dvh flex items-center justify-center app-canvas-bg p-4">
        <AppErrorFeedback
          className="w-full max-w-md bg-[var(--app-surface)]"
          title={t.auth.statusErrorTitle}
          message={t.auth.statusErrorDesc}
          details={error ? resolveApiErrorMessage(error, t.apiErrors) : undefined}
          onRetry={() => void refetch()}
          retryLabel={t.status.retry}
        />
      </div>
    )
  }

  if (auth?.auth_required && !auth.authenticated) {
    return (
      <AuthGate
        oauthForgeEnabled={Boolean(auth.oauth_forge_enabled)}
        forgeType={auth.forge_type}
        adminTokenEnabled={auth.admin_token_enabled !== false}
        passkeyEnabled={Boolean(auth.passkey_enabled)}
        passkeyAvailable={Boolean(auth.passkey_available)}
        onAuthenticated={() => void qc.invalidateQueries({ queryKey: ['auth'] })}
      />
    )
  }

  return (
    <BrowserRouter>
      <Routes>
        <Route element={<AppShell authRequired={Boolean(auth?.auth_required)} user={auth?.user} />}>
          {CONSOLE_ROUTES.map((route) => {
            const RouteComponent = CONSOLE_ROUTE_COMPONENTS[route.id]
            return (
              <Route
                key={route.id}
                path={route.path}
                element={
                  <LazyRoute>
                    <RouteComponent />
                  </LazyRoute>
                }
              />
            )
          })}
          <Route
            path="/auth/cli"
            element={
              <LazyRoute>
                <CliAuthorizePage />
              </LazyRoute>
            }
          />
          <Route
            path="/cli/authorize/:requestId"
            element={
              <LazyRoute>
                <CliAuthorizePage />
              </LazyRoute>
            }
          />
          <Route
            path="/cli/authorize"
            element={
              <LazyRoute>
                <CliAuthorizePage />
              </LazyRoute>
            }
          />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </BrowserRouter>
  )
}

export function App({ client }: { client?: QueryClient } = {}) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const [pendingLeave, setPendingLeave] = useState<{ items: string; resolve: (ok: boolean) => void } | null>(null)

  const handleConfirmNavigation = useCallback((entries: readonly UnsavedChangesEntry[]) => {
    const items = entries.map((entry) => entry.label || entry.id).join(', ')
    return new Promise<boolean>((resolve) => {
      setPendingLeave({ items, resolve })
    })
  }, [])

  const settlePendingLeave = useCallback((confirmed: boolean) => {
    setPendingLeave((prev) => {
      prev?.resolve(confirmed)
      return null
    })
  }, [])

  return (
    <WorkbenchUiProvider locale={locale} storagePrefix="mergerail">
      <ShortcutProvider>
        <UnsavedChangesProvider warnOnBeforeUnload={true} onConfirmNavigation={handleConfirmNavigation}>
          <ToastProvider renderToaster>
            <ToastBridge />
            <AppErrorBoundary title={t.status.unexpectedErrorTitle} retryLabel={t.status.retry}>
              <QueryClientProvider client={client ?? defaultQueryClient}>
                <AppContent />
              </QueryClientProvider>
            </AppErrorBoundary>
            <ConfirmDialog
              open={Boolean(pendingLeave)}
              onOpenChange={(open) => {
                if (!open) settlePendingLeave(false)
              }}
              danger
              title={t.status.unsavedChanges}
              description={pendingLeave ? t.status.unsavedLeaveConfirm.replace('{items}', pendingLeave.items) : ''}
              confirmLabel={t.status.confirm}
              cancelLabel={t.status.cancel}
              onConfirm={() => settlePendingLeave(true)}
            />
          </ToastProvider>
        </UnsavedChangesProvider>
      </ShortcutProvider>
    </WorkbenchUiProvider>
  )
}
