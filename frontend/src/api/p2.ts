import { buildQuery, request, requestBlob } from './authSession'
import type {
  ActionResult,
  ChatOpsStatusResponse,
  CreateRepoRevertRequest,
  CreateRepoRevertResponse,
  OffsiteBackupListResponse,
  OffsiteBackupPushResponse,
  OffsiteBackupRestoreRequest,
  OffsiteBackupRestoreResponse,
  OffsiteBackupRotateKeysRequest,
  OffsiteBackupRotateKeysResponse,
  PolicyRulesEvalRequest,
  PolicyRulesEvalResponse,
  RepoOpenPullsResponse,
  SecurityAuditCategory,
  SecurityAuditResult,
  SetPriorityRequest,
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

  rotateOffsiteBackupKeys: (body: OffsiteBackupRotateKeysRequest = {}) =>
    request<OffsiteBackupRotateKeysResponse>('/api/v1/system/backups/offsite/rotate-keys', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  getChatOpsStatus: () => request<ChatOpsStatusResponse>('/api/v1/chatops/status'),

  revertRepoMerge: (owner: string, repo: string, body: CreateRepoRevertRequest) =>
    request<CreateRepoRevertResponse>(`/api/v1/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/revert`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  listRepoOpenPulls: (owner: string, repo: string) =>
    request<RepoOpenPullsResponse>(`/api/v1/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/open-pulls`),

  enqueuePullRequest: (owner: string, repo: string, pr: number) =>
    request<ActionResult>(
      `/api/v1/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/pulls/${pr}/enqueue`,
      { method: 'POST' },
    ),

  setPullRequestPriority: (owner: string, repo: string, pr: number, body: SetPriorityRequest) =>
    request<ActionResult>(
      `/api/v1/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/pulls/${pr}/priority`,
      {
        method: 'PATCH',
        body: JSON.stringify(body),
      },
    ),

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
    const { blob, response } = await requestBlob(`/api/v1/audit-logs/export${query}`, { method: 'GET' })
    const cd = response.headers.get('Content-Disposition') ?? ''
    const match = /filename="?([^";]+)"?/i.exec(cd)
    const fallbackName = `mergerail-audit.${params.format}`
    return {
      blob,
      filename: match?.[1] || fallbackName,
    }
  },
}
