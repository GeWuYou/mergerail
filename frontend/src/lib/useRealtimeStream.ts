import { useCallback, useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import {
  connectEventStream,
  useAdaptivePollInterval,
  useEventStreamInvalidation,
  type EventStreamClient,
  type RawSseFrame,
  type RealtimeEvent,
} from '@gewuyou/gkit-ui/realtime'
import { ensureFreshAccessToken, refreshSessionWithOutcome, subscribeAuthChange } from '@/api/client'
import { useUIStore, type RealtimeTopic } from '@/stores/uiStore'

const VALID_TOPICS = new Set<RealtimeTopic>([
  'overview',
  'queues',
  'events',
  'audit',
  'analytics',
  'repos',
  'policies',
  'settings',
  'access',
  'update',
])

const TOPIC_QUERY_KEYS: Record<RealtimeTopic, readonly (readonly string[])[]> = {
  overview: [['overview']],
  queues: [['queues'], ['queue-history'], ['queue-item-diagnostics'], ['repo-stacks']],
  events: [['events'], ['dashboard-recent-events'], ['notifications-recent-events']],
  audit: [['security-audit-logs']],
  analytics: [
    ['analytics'],
    ['flaky-jobs'],
    ['runners'],
    ['diagnostic-brief'],
    ['webhook-deliveries'],
    ['webhook-delivery-detail'],
  ],
  repos: [['repos'], ['repos-available'], ['repo-onboarding']],
  policies: [['policy-global'], ['policy-pools'], ['policy-repos'], ['naming-catalog'], ['policy-simulator-repos']],
  settings: [
    ['system-settings'],
    ['notification-channels'],
    ['notification-deliveries'],
    ['system-backups'],
    ['offsite-backups'],
    ['chatops-status'],
  ],
  access: [
    ['access-users'],
    ['roles'],
    ['permissions'],
    ['access-sessions'],
    ['access-tokens'],
    ['access-passkeys'],
    ['auth'],
  ],
  update: [['system-update']],
}

const RECOVERY_QUERY_KEYS: readonly (readonly string[])[] = (() => {
  const seen = new Set<string>()
  const result: (readonly string[])[] = []
  for (const entries of Object.values(TOPIC_QUERY_KEYS)) {
    for (const key of entries) {
      const sig = key.join('\u0000')
      if (!seen.has(sig)) {
        seen.add(sig)
        result.push(key)
      }
    }
  }
  return result
})()

const CONNECTED_FALLBACK_POLL_MS = 60_000

let activeReconnectHandler: (() => void) | null = null
let activeFlushHandler: (() => void) | null = null

export function triggerRealtimeReconnect(): void {
  activeReconnectHandler?.()
}

function parseValidTopics(raw: unknown): RealtimeTopic[] {
  if (!Array.isArray(raw)) return []
  const out: RealtimeTopic[] = []
  for (const item of raw) {
    if (typeof item === 'string' && VALID_TOPICS.has(item as RealtimeTopic)) {
      out.push(item as RealtimeTopic)
    }
  }
  return out
}

function parseMergeRailSseFrame(raw: RawSseFrame): RealtimeEvent | null {
  let parsed: unknown
  try {
    parsed = raw.data ? JSON.parse(raw.data) : undefined
  } catch {
    parsed = undefined
  }
  const topics =
    raw.event === 'invalidate' && parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? parseValidTopics((parsed as Record<string, unknown>).topics)
      : []
  return {
    id: raw.id,
    event: raw.event,
    data: raw.data,
    parsed,
    topic: topics[0],
    topics,
    scopes: [],
  }
}

function invalidateRealtimeTopics(qc: ReturnType<typeof useQueryClient>, topics: readonly RealtimeTopic[]): void {
  if (topics.length === 0) return
  const keys = new Set<string>()
  const prefixes: (readonly string[])[] = []
  for (const topic of topics) {
    const entries = TOPIC_QUERY_KEYS[topic]
    if (!entries) continue
    for (const prefix of entries) {
      const sig = prefix.join('\u0000')
      if (!keys.has(sig)) {
        keys.add(sig)
        prefixes.push(prefix)
      }
    }
  }
  for (const queryKey of prefixes) {
    void qc.invalidateQueries({ queryKey })
  }
}

function invalidateActiveRecoveryQueries(qc: ReturnType<typeof useQueryClient>): void {
  for (const queryKey of RECOVERY_QUERY_KEYS) {
    void qc.invalidateQueries({ queryKey, refetchType: 'active' })
  }
}

export const realtimeConnector = {
  connect: connectEventStream,
}

export function useRealtimeStream(enabled = true): void {
  const qc = useQueryClient()
  const realtimePaused = useUIStore((s) => s.realtimePaused)
  const [streamClient, setStreamClient] = useState<EventStreamClient | null>(null)

  useEffect(() => {
    const setRealtimeStatus = useUIStore.getState().setRealtimeStatus
    if (!enabled) {
      setStreamClient(null)
      setRealtimeStatus('idle')
      return
    }

    let client: EventStreamClient | null = null

    const startClient = () => {
      client?.destroy()
      client = realtimeConnector.connect({
        url: '/api/v1/stream',
        credentials: 'same-origin',
        debounceMs: 150,
        baseReconnectDelayMs: 3_000,
        maxReconnectDelayMs: 60_000,
        watchdogMs: 45_000,
        headers: async (): Promise<Record<string, string>> => {
          const token = await ensureFreshAccessToken()
          return token ? { Authorization: `Bearer ${token}` } : {}
        },
        refreshToken: async () => {
          const outcome = await refreshSessionWithOutcome()
          return outcome.status === 'ok' && Boolean(outcome.data)
        },
        parseEvent: parseMergeRailSseFrame,
      })
      setStreamClient(client)
    }

    const unsubAuth = subscribeAuthChange((ev) => {
      if (ev.type === 'logout' || ev.type === 'expired') {
        client?.stop()
        setRealtimeStatus('idle')
        return
      }
      if (ev.type === 'refreshed') {
        if (client?.getStatus() !== 'connected') {
          client?.reconnect()
        }
      }
    })

    const reconnectHandler = () => {
      startClient()
      invalidateActiveRecoveryQueries(qc)
    }
    activeReconnectHandler = reconnectHandler
    startClient()

    return () => {
      if (activeReconnectHandler === reconnectHandler) {
        activeReconnectHandler = null
      }
      unsubAuth()
      client?.destroy()
      client = null
      setStreamClient(null)
    }
  }, [enabled, qc])

  const handleInvalidate = useCallback(
    (rawTopics: readonly string[]) => {
      const topics = parseValidTopics(rawTopics)
      if (topics.length > 0) invalidateRealtimeTopics(qc, topics)
    },
    [qc],
  )

  const handleReconnect = useCallback(() => {
    invalidateActiveRecoveryQueries(qc)
  }, [qc])

  const { status, bufferedTopics, flush } = useEventStreamInvalidation({
    client: streamClient,
    paused: realtimePaused,
    onInvalidate: handleInvalidate,
    onReconnect: handleReconnect,
  })

  useEffect(() => {
    useUIStore.getState().setRealtimeStatus(enabled ? status : 'idle')
  }, [enabled, status])

  useEffect(() => {
    if (!enabled) return
    useUIStore.getState().setBufferedTopics(parseValidTopics(bufferedTopics))
  }, [enabled, bufferedTopics])

  useEffect(() => {
    if (!enabled) return
    activeFlushHandler = flush
    return () => {
      if (activeFlushHandler === flush) {
        activeFlushHandler = null
      }
    }
  }, [enabled, flush])
}

export function useRealtimePauseControls() {
  const qc = useQueryClient()
  const realtimePaused = useUIStore((s) => s.realtimePaused)
  const bufferedTopics = useUIStore((s) => s.bufferedTopics)
  const setRealtimePaused = useUIStore((s) => s.setRealtimePaused)
  const consumeBufferedTopics = useUIStore((s) => s.consumeBufferedTopics)

  const pause = useCallback(() => {
    setRealtimePaused(true)
  }, [setRealtimePaused])

  const resume = useCallback(() => {
    setRealtimePaused(false)
    if (activeFlushHandler) {
      activeFlushHandler()
      consumeBufferedTopics()
      return
    }
    const flushed = consumeBufferedTopics()
    if (flushed.length > 0) {
      invalidateRealtimeTopics(qc, flushed)
    }
  }, [consumeBufferedTopics, qc, setRealtimePaused])

  return {
    paused: realtimePaused,
    bufferedTopics,
    bufferedCount: bufferedTopics.length,
    pause,
    resume,
    toggle: realtimePaused ? resume : pause,
  }
}

export function useAdaptiveRefetchInterval(fallbackMs: number): number | false {
  const realtimeStatus = useUIStore((s) => s.realtimeStatus)
  const realtimePaused = useUIStore((s) => s.realtimePaused)
  return useAdaptivePollInterval({
    status: realtimeStatus,
    connectedIntervalMs: CONNECTED_FALLBACK_POLL_MS,
    degradedIntervalMs: fallbackMs,
    enabled: !realtimePaused,
  })
}
