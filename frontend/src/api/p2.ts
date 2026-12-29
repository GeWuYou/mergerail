import { buildQuery, getAccessToken, request } from './authSession'
import { ApiError } from './clientError'
import type {
  ChatOpsStatusResponse,
  OffsiteBackupListResponse,
  OffsiteBackupPushResponse,
  OffsiteBackupRestoreRequest,
  OffsiteBackupRestoreResponse,
  PolicyRulesEvalRequest,
  PolicyRulesEvalResponse,
  SecurityAuditCategory,
  SecurityAuditResult,
} from './types'

export interface AuditSiemExportParams {
  format: 'jsonl' | 'csv'
  category?: SecurityAuditCategory
  action?: string
  result?: SecurityAuditResult
  actor?: string
  q?: string
  since?: string
  until?: string
}

export const p2Api = {
  evaluatePolicyRules: (body: PolicyRulesEvalRequest) =>
    request<PolicyRulesEvalResponse>('/api/v1/policies/rules/evaluate', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  listOffsiteBackups: () => request<OffsiteBackupListResponse>('/api/v1/system/backups/offsite'),

  pushOffsiteBackup: () =>
    request<OffsiteBackupPushResponse>('/api/v1/system/backups/offsite/push', { method: 'POST' }),

  restoreOffsiteBackup: (body: OffsiteBackupRestoreRequest) =>
    request<OffsiteBackupRestoreResponse>('/api/v1/system/backups/offsite/restore', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  getChatOpsStatus: () => request<ChatOpsStatusResponse>('/api/v1/chatops/status'),

  exportSecurityAuditLogs: async (params: AuditSiemExportParams): Promise<{ blob: Blob; filename: string }> => {
    const query = buildQuery({
      format: params.format,
      category: params.category,
      action: params.action,
      result: params.result,
      actor: params.actor,
      q: params.q,
      since: params.since,
      until: params.until,
    })
    const headers = new Headers()
    const token = getAccessToken()
    if (token) headers.set('Authorization', `Bearer ${token}`)
    const res = await fetch(`/api/v1/audit-logs/export${query}`, {
      method: 'GET',
      credentials: 'include',
      headers,
    })
    if (!res.ok) {
      throw new ApiError(res.status, 'export_failed', `HTTP ${res.status}`)
    }
    const cd = res.headers.get('Content-Disposition') ?? ''
    const match = /filename="?([^";]+)"?/i.exec(cd)
    const fallbackName = `mergerail-audit.${params.format}`
    return {
      blob: await res.blob(),
      filename: match?.[1] || fallbackName,
    }
  },
}
