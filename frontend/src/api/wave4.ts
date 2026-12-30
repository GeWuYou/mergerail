import { buildQuery, request } from './authSession'
import type {
  ApplyUpdaterUpdateRequest,
  MigrateLegacyNotificationRequest,
  MigrateLegacyNotificationResponse,
  OffsiteBackupRotateKeysRequest,
  OffsiteBackupRotateKeysResponse,
  RepoEffectivePolicyResponse,
  UpdateOperationStatus,
} from './types'

export const wave4Api = {
  getRepoEffectivePolicy: (owner: string, repo: string, opts?: { base_branch?: string; include_repo_file?: boolean }) =>
    request<RepoEffectivePolicyResponse>(
      `/api/v1/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/effective-policy${buildQuery({
        base_branch: opts?.base_branch,
        include_repo_file: opts?.include_repo_file !== undefined ? String(opts.include_repo_file) : undefined,
      })}`,
    ),

  applyUpdaterSelfUpdate: (body: ApplyUpdaterUpdateRequest = {}) =>
    request<UpdateOperationStatus>('/api/v1/system/update/updater', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  rotateOffsiteBackupKeys: (body: OffsiteBackupRotateKeysRequest = {}) =>
    request<OffsiteBackupRotateKeysResponse>('/api/v1/system/backups/offsite/rotate-keys', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  migrateLegacyNotificationChannel: (body: MigrateLegacyNotificationRequest = {}) =>
    request<MigrateLegacyNotificationResponse>('/api/v1/notifications/channels/migrate-legacy', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
}
