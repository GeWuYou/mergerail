import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './clientError'
import { ensureFreshAccessToken, getAccessToken, request, requestBlob, setAccessToken } from './authSession'
import { p2Api } from './p2'

describe('authSession token freshness and single-refresh 401 retry', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    setAccessToken(null)
  })

  it('proactively refreshes an expiring token in ensureFreshAccessToken', async () => {
    setAccessToken('expiring-jwt', 10)
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          authenticated: true,
          auth_required: true,
          access_token: 'fresh-jwt',
          token_type: 'Bearer',
          expires_in: 900,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )

    const token = await ensureFreshAccessToken()
    expect(token).toBe('fresh-jwt')
    expect(getAccessToken()).toBe('fresh-jwt')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/auth/refresh')
  })

  it('retries directly without a second refresh when token already rotated during an in-flight 401', async () => {
    setAccessToken('stale-jwt', 900)
    let refreshCalls = 0
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = String(input)
      if (url === '/api/v1/auth/refresh') {
        refreshCalls++
        return new Response(
          JSON.stringify({
            authenticated: true,
            auth_required: true,
            access_token: 'rotated-jwt',
            token_type: 'Bearer',
            expires_in: 900,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      const authHeader = (init?.headers as Record<string, string> | undefined)?.Authorization
      if (authHeader === 'Bearer stale-jwt') {
        // Simulate a sibling request/tab rotating memoryAccessToken while this request returned 401.
        setAccessToken('sibling-rotated-jwt', 900)
        return new Response(JSON.stringify({ code: 'unauthorized', message: 'expired' }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })

    const res = await request<{ ok: boolean }>('/api/v1/overview')
    expect(res).toEqual({ ok: true })
    expect(refreshCalls).toBe(0)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    const [, retryInit] = fetchMock.mock.calls[1]
    expect((retryInit?.headers as Record<string, string>).Authorization).toBe('Bearer sibling-rotated-jwt')
  })

  it('requestBlob proactively refreshes, retries once on 401, and downloads via exportSecurityAuditLogs', async () => {
    setAccessToken('expired-blob-jwt', 900)
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = String(input)
      if (url === '/api/v1/auth/refresh') {
        return new Response(
          JSON.stringify({
            authenticated: true,
            auth_required: true,
            access_token: 'fresh-blob-jwt',
            token_type: 'Bearer',
            expires_in: 900,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      const headers = (init?.headers as Record<string, string> | undefined) ?? {}
      expect(headers['Content-Type']).toBeUndefined()
      if (headers.Authorization === 'Bearer expired-blob-jwt') {
        return new Response(JSON.stringify({ code: 'unauthorized', message: 'expired' }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response('{"event":"login"}\n', {
        status: 200,
        headers: {
          'Content-Type': 'application/x-ndjson',
          'Content-Disposition': 'attachment; filename="audit-2026.jsonl"',
        },
      })
    })

    const exported = await p2Api.exportSecurityAuditLogs({ format: 'jsonl', category: 'auth' })
    expect(exported.filename).toBe('audit-2026.jsonl')
    expect(await exported.blob.text()).toBe('{"event":"login"}\n')
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(getAccessToken()).toBe('fresh-blob-jwt')
  })

  it('requestBlob decodes structured JSON error responses into ApiError', async () => {
    setAccessToken('valid-jwt', 900)
    vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      new Response(JSON.stringify({ code: 'forbidden', message: 'admin role required' }), {
        status: 403,
        headers: { 'Content-Type': 'application/json' },
      }),
    )

    await expect(requestBlob('/api/v1/audit-logs/export?format=csv', { method: 'GET' })).rejects.toMatchObject({
      name: 'ApiError',
      status: 403,
      code: 'forbidden',
      message: 'admin role required',
    } satisfies Partial<ApiError>)
  })
})
