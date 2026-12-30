import { Suspense, useEffect, useRef, useState } from 'react'
import { ChevronDown, Fingerprint, GitBranch, Lock } from 'lucide-react'
import { api, ApiError } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { BrandMark } from '@/components/branding/BrandMark'
import {
  AppCollapsible,
  AppErrorBoundary,
  AppFormValidationFeedback,
  AppScrollArea,
  Button,
  CardContent,
  Input,
  Label,
  lazyWithChunkRecovery,
} from '@gewuyou/gkit-ui'
import { AppearanceMenu } from './AppearanceMenu'
import { LocaleMenu } from './LocaleMenu'
import { cn } from '@/lib/utils'
import { formatWebAuthnError, getPasskeyAssertion, isPasskeySupported } from '@/lib/webauthn'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

const AuthParticleStage = lazyWithChunkRecovery(() => import('./AuthParticleStage'), { storageKey: 'mq_chunk_reload' })

interface AuthGateProps {
  oauthForgeEnabled?: boolean
  forgeType?: string
  adminTokenEnabled?: boolean
  passkeyEnabled?: boolean
  passkeyAvailable?: boolean
  onAuthenticated: () => void
  onOAuthRedirect?: (url: string) => void
}

export function buildForgeOAuthStartURL(pathname: string, search: string): string {
  const rawPath = pathname || '/'
  if (!rawPath.startsWith('/') || rawPath.startsWith('//') || rawPath.includes('\\')) {
    return '/api/v1/auth/oauth/forge/start'
  }
  const params = new URLSearchParams(search || '')
  params.delete('auth_error')
  const cleanSearch = params.toString()
  const target = cleanSearch ? `${rawPath}?${cleanSearch}` : rawPath
  if (target === '/') {
    return '/api/v1/auth/oauth/forge/start'
  }
  return `/api/v1/auth/oauth/forge/start?return_to=${encodeURIComponent(target)}`
}

export function AuthGate({
  oauthForgeEnabled = false,
  forgeType = 'gitea',
  adminTokenEnabled = true,
  passkeyEnabled = false,
  passkeyAvailable = false,
  onAuthenticated,
  onOAuthRedirect,
}: AuthGateProps) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const cardRef = useRef<HTMLDivElement | null>(null)
  const tokenToggleRef = useRef<HTMLButtonElement | null>(null)
  const [pulseNonce, setPulseNonce] = useState(0)
  const forgeDisplayName =
    forgeType === 'forgejo'
      ? 'Forgejo'
      : forgeType === 'github'
        ? 'GitHub'
        : forgeType === 'gitlab'
          ? 'GitLab'
          : 'Gitea'
  const showPasskeyButton = passkeyEnabled && passkeyAvailable && isPasskeySupported()
  const hasPrimaryAuth = showPasskeyButton || oauthForgeEnabled
  const [token, setToken] = useState('')
  const [authErrorCode, setAuthErrorCode] = useState(() => {
    if (typeof window === 'undefined') return ''
    return new URLSearchParams(window.location.search).get('auth_error') ?? ''
  })
  const [submitError, setSubmitError] = useState('')
  const [tokenError, setTokenError] = useState('')
  const [loading, setLoading] = useState(false)
  const [passkeyLoading, setPasskeyLoading] = useState(false)
  const [showTokenForm, setShowTokenForm] = useState(!hasPrimaryAuth)
  const error =
    submitError || (authErrorCode ? `${t.auth.oauthError.replace('{forge}', forgeDisplayName)}: ${authErrorCode}` : '')

  useEffect(() => {
    document.title = `${t.auth.title} — ${t.brand}`
  }, [t.auth.title, t.brand])

  const triggerStagePulse = () => setPulseNonce((n) => n + 1)

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    triggerStagePulse()
    setAuthErrorCode('')
    setSubmitError('')
    setTokenError('')
    if (!token.trim()) {
      setTokenError(t.auth.invalid)
      return
    }
    setLoading(true)
    try {
      await api.login(token.trim())
      onAuthenticated()
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setTokenError(t.auth.invalid)
      } else {
        setTokenError(resolveApiErrorMessage(err, t.apiErrors))
      }
    } finally {
      setLoading(false)
    }
  }

  async function handlePasskeyLogin() {
    triggerStagePulse()
    setAuthErrorCode('')
    setSubmitError('')
    setPasskeyLoading(true)
    try {
      const challenge = await api.beginPasskeyLogin()
      const assertion = await getPasskeyAssertion(challenge.public_key)
      await api.finishPasskeyLogin(challenge.challenge_id, assertion)
      onAuthenticated()
    } catch (err) {
      setSubmitError(formatWebAuthnError(err, t.auth, t.apiErrors))
    } finally {
      setPasskeyLoading(false)
    }
  }

  function handleForgeOAuth() {
    triggerStagePulse()
    const startUrl =
      typeof window === 'undefined'
        ? '/api/v1/auth/oauth/forge/start'
        : buildForgeOAuthStartURL(window.location.pathname, window.location.search)
    if (onOAuthRedirect) {
      onOAuthRedirect(startUrl)
      return
    }
    window.location.href = startUrl
  }

  return (
    <div className="h-dvh w-full app-canvas-bg relative overflow-hidden">
      <AppErrorBoundary fallback={null}>
        <Suspense fallback={null}>
          <AuthParticleStage cardRef={cardRef} pulseNonce={pulseNonce} />
        </Suspense>
      </AppErrorBoundary>

      <AppScrollArea className="h-full w-full relative z-10">
        <div className="min-h-dvh flex flex-col p-4 sm:p-5">
          <div className="flex justify-end sm:fixed sm:top-5 sm:right-5 z-20 shrink-0 mb-3 sm:mb-0">
            <div className="inline-flex items-center gap-1.5 rounded-xl border border-[var(--app-border)] bg-[var(--app-header-bg)] p-1 backdrop-blur-md shadow-[var(--app-shadow-card)]">
              <AppearanceMenu />
              <LocaleMenu />
            </div>
          </div>

          <div className="flex-1 flex items-center justify-center">
            <div ref={cardRef} className="w-full max-w-md overflow-hidden rounded-2xl app-auth-glass-card">
              <div className="h-[2px] w-full app-auth-accent-bar" aria-hidden="true" />
              <div
                className="px-6 pt-6 pb-5 border-b border-[var(--app-border)]/80"
                style={{ backgroundImage: 'var(--app-hero-wash)' }}
              >
                <div className="flex items-center gap-3.5">
                  <BrandMark className="h-11 w-11 shrink-0 rounded-xl shadow-xs" />
                  <div className="min-w-0">
                    <h1 className="text-lg font-semibold tracking-tight text-[var(--app-fg)] leading-tight">
                      {t.brand}
                    </h1>
                    <p className="text-xs text-[var(--app-fg-muted)] mt-0.5">{t.auth.title}</p>
                  </div>
                </div>
              </div>
              <CardContent className="p-6 space-y-5">
                <p className="text-sm text-[var(--app-fg-muted)] leading-relaxed">{t.auth.desc}</p>

                {error && (
                  <div
                    role="alert"
                    className="rounded-lg border border-[var(--app-danger-border)] bg-[var(--app-danger-soft)] px-3 py-2 text-xs text-[var(--app-danger)]"
                  >
                    {error}
                  </div>
                )}

                {hasPrimaryAuth && (
                  <div className="space-y-3">
                    {showPasskeyButton && (
                      <Button
                        type="button"
                        size="lg"
                        data-action-layout="block"
                        className="w-full"
                        onClick={() => void handlePasskeyLogin()}
                        disabled={passkeyLoading}
                      >
                        <Fingerprint className="h-4 w-4" />
                        <span>{passkeyLoading ? t.auth.passkeySigningIn : t.auth.signInPasskey}</span>
                      </Button>
                    )}
                    {oauthForgeEnabled && (
                      <Button
                        type="button"
                        size="lg"
                        variant={showPasskeyButton ? 'outline' : 'default'}
                        data-action-layout="block"
                        className="w-full"
                        onClick={handleForgeOAuth}
                      >
                        <GitBranch className="h-4 w-4" />
                        <span>{t.auth.signInForge.replace('{forge}', forgeDisplayName)}</span>
                      </Button>
                    )}
                    {adminTokenEnabled && (
                      <button
                        ref={tokenToggleRef}
                        type="button"
                        aria-expanded={showTokenForm}
                        data-action-layout="block"
                        onClick={() => {
                          triggerStagePulse()
                          setShowTokenForm((v) => !v)
                        }}
                        className="w-full flex items-center justify-center gap-1.5 rounded-md text-xs text-[var(--app-fg-muted)] hover:text-[var(--app-fg)] py-1 cursor-pointer transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
                      >
                        <span>{t.auth.tokenToggle}</span>
                        <ChevronDown
                          className={cn(
                            'h-3.5 w-3.5 transition-transform duration-[var(--app-motion-ui)] ease-[var(--app-motion-easing)]',
                            showTokenForm && 'rotate-180',
                          )}
                        />
                      </button>
                    )}
                  </div>
                )}

                {adminTokenEnabled && (
                  <AppCollapsible open={showTokenForm} triggerRef={tokenToggleRef} testId="auth-token-collapsible">
                    <form onSubmit={handleSubmit} className="space-y-4">
                      <div className="space-y-1.5">
                        <Label htmlFor="admin-token-input">MERGERAIL_ADMIN_TOKEN</Label>
                        <div className="relative">
                          <Lock className="h-4 w-4 text-[var(--app-fg-faint)] absolute left-3 top-2.5" />
                          <Input
                            id="admin-token-input"
                            type="password"
                            value={token}
                            onFocus={triggerStagePulse}
                            onChange={(e) => {
                              setToken(e.target.value)
                              if (tokenError) setTokenError('')
                            }}
                            placeholder={t.auth.placeholder}
                            className="pl-9"
                            autoFocus={!hasPrimaryAuth}
                            required
                          />
                        </div>
                      </div>
                      <AppFormValidationFeedback error={tokenError || null} fieldId="admin-token-input" />
                      <Button
                        type="submit"
                        size="lg"
                        variant={hasPrimaryAuth ? 'outline' : 'default'}
                        data-action-layout="block"
                        className="w-full"
                        disabled={loading || !token.trim()}
                      >
                        {t.auth.submit}
                      </Button>
                    </form>
                  </AppCollapsible>
                )}
              </CardContent>
            </div>
          </div>
        </div>
      </AppScrollArea>
    </div>
  )
}
