import { useEffect, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  Badge,
  Button,
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  Textarea,
} from '@gewuyou/gkit-ui'
import { FlaskConical } from 'lucide-react'
import type { PolicyRule, PolicyRulesEvalResponse } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { p2Api } from '@/api/p2'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { csvToList } from './policyHelpers'

export function PolicyRulesDryRunDialog({
  open,
  onOpenChange,
  draftRules,
  initialRepo,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  draftRules?: PolicyRule[]
  initialRepo?: string
}) {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const tr = t.p2.rules

  const [repo, setRepo] = useState(initialRepo ?? '')
  const [baseBranch, setBaseBranch] = useState('main')
  const [changedFiles, setChangedFiles] = useState('')
  const [labels, setLabels] = useState('')
  const [explicitCodeowners, setExplicitCodeowners] = useState('')
  const [codeownersContent, setCodeownersContent] = useState('')
  const [result, setResult] = useState<PolicyRulesEvalResponse | null>(null)

  useEffect(() => {
    if (!open) {
      setResult(null)
      return
    }
    if (initialRepo !== undefined) {
      setRepo(initialRepo)
      setResult(null)
    }
  }, [open, initialRepo])

  const hasDraftRules = draftRules !== undefined

  const evalMut = useMutation({
    mutationFn: () => {
      const codeownersList = csvToList(explicitCodeowners)
      return p2Api.evaluatePolicyRules({
        repo: repo.trim() || undefined,
        base_branch: baseBranch.trim() || 'main',
        changed_files: csvToList(changedFiles),
        labels: csvToList(labels),
        codeowners: codeownersList.length > 0 ? codeownersList : undefined,
        codeowners_content: codeownersContent.trim() || undefined,
        rules: hasDraftRules ? draftRules : undefined,
      })
    },
    onSuccess: (res) => setResult(res),
    onError: (err: Error) => showToast('error', resolveApiErrorMessage(err, t.apiErrors)),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent scrollable={false} stickyLayout className="sm:w-[min(94vw,44rem)]">
        <DialogHeader sticky>
          <DialogTitle>{tr.dryRunTitle}</DialogTitle>
          <DialogDescription>{tr.dryRunDesc}</DialogDescription>
        </DialogHeader>

        <DialogBody>
          <div className="space-y-3.5">
            {hasDraftRules && draftRules && (
              <div
                data-testid="policy-rules-draft-banner"
                className="rounded-lg border border-[var(--app-info-border)] bg-[var(--app-info-soft)] px-3 py-2 text-xs text-[var(--app-fg)]"
              >
                {tr.dryRunDraftBanner.replace('{count}', String(draftRules.length))}
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div className="space-y-1">
                <Label htmlFor="rules-eval-repo">{tr.dryRunRepo}</Label>
                <Input
                  id="rules-eval-repo"
                  value={repo}
                  placeholder="acme/core"
                  onChange={(e) => {
                    setRepo(e.target.value)
                    setResult(null)
                  }}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="rules-eval-branch">{tr.dryRunBaseBranch}</Label>
                <Input
                  id="rules-eval-branch"
                  value={baseBranch}
                  placeholder="main"
                  onChange={(e) => setBaseBranch(e.target.value)}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="rules-eval-files">{tr.dryRunFiles}</Label>
                <Input
                  id="rules-eval-files"
                  value={changedFiles}
                  placeholder="backend/internal/auth/jwt.go, migrations/025.sql"
                  className="font-mono text-xs"
                  onChange={(e) => setChangedFiles(e.target.value)}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="rules-eval-labels">{tr.dryRunLabels}</Label>
                <Input
                  id="rules-eval-labels"
                  value={labels}
                  placeholder="merge-queue, hotfix"
                  onChange={(e) => setLabels(e.target.value)}
                />
              </div>
            </div>

            <div className="space-y-1">
              <Label htmlFor="rules-eval-owners-list">{tr.dryRunCodeownersOverride}</Label>
              <Input
                id="rules-eval-owners-list"
                value={explicitCodeowners}
                placeholder={tr.dryRunCodeownersOverridePlaceholder}
                className="font-mono text-xs"
                onChange={(e) => setExplicitCodeowners(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="rules-eval-codeowners">{tr.dryRunCodeowners}</Label>
              <Textarea
                id="rules-eval-codeowners"
                rows={3}
                value={codeownersContent}
                placeholder="/backend/internal/auth/** @org/security"
                className="font-mono text-xs"
                onChange={(e) => setCodeownersContent(e.target.value)}
              />
            </div>

            {result && (
              <div
                data-testid="policy-rules-eval-result"
                className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-3 text-xs"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant={result.matched_rules.length > 0 ? 'success' : 'neutral'}>
                    {tr.dryRunMatchedCount.replace('{count}', String(result.matched_rules.length))}
                  </Badge>
                  {result.resolved_codeowners.length > 0 && (
                    <span className="font-mono text-[var(--app-fg-muted)]">
                      {tr.dryRunResolvedOwners.replace('{owners}', result.resolved_codeowners.join(', '))}
                    </span>
                  )}
                </div>

                {result.matched_rules.length === 0 ? (
                  <p className="text-[var(--app-fg-muted)] m-0">{tr.dryRunNoMatches}</p>
                ) : (
                  <div className="space-y-1">
                    <div className="font-medium text-[var(--app-fg)]">{tr.dryRunEffectiveActions}</div>
                    <div className="flex flex-wrap gap-1.5">
                      {result.priority_weight !== null && result.priority_weight !== undefined && (
                        <Badge variant="info">
                          {tr.actionPriority.replace('{value}', String(result.priority_weight))}
                        </Badge>
                      )}
                      {result.lane && <Badge variant="info">{tr.actionLane.replace('{value}', result.lane)}</Badge>}
                      {result.extra_approvals > 0 && (
                        <Badge variant="warning">
                          {tr.actionExtraApprovals.replace('{count}', String(result.extra_approvals))}
                        </Badge>
                      )}
                      {result.required_checks.map((chk) => (
                        <Badge key={chk} variant="neutral" className="font-mono">
                          {chk}
                        </Badge>
                      ))}
                      {result.auto_hold && (
                        <Badge variant="danger">{result.auto_hold_reason || tr.actionAutoHold}</Badge>
                      )}
                      {result.freeze_override !== null && result.freeze_override !== undefined && (
                        <Badge variant="warning">
                          {tr.actionFreezeOverride.replace(
                            '{value}',
                            result.freeze_override ? t.policies.optionTrue : t.policies.optionFalse,
                          )}
                        </Badge>
                      )}
                    </div>
                  </div>
                )}

                {result.explanations.length > 0 && (
                  <ul className="space-y-1.5">
                    {result.explanations.map((ex) => (
                      <li
                        key={`${ex.index}-${ex.rule_name}`}
                        className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] px-2.5 py-2 space-y-0.5"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-medium text-[var(--app-fg)]">{ex.rule_name}</span>
                          <Badge variant={ex.matched ? 'success' : 'neutral'}>
                            {ex.matched ? tr.matchBadge : tr.skipBadge}
                          </Badge>
                        </div>
                        <p className="text-xs text-[var(--app-fg-muted)] m-0">{ex.reasons.join(' · ')}</p>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </div>
        </DialogBody>

        <DialogFooter sticky>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t.status.cancel}
          </Button>
          <Button
            type="button"
            disabled={evalMut.isPending}
            data-testid="run-rules-eval-btn"
            onClick={() => evalMut.mutate()}
          >
            <FlaskConical className="h-3.5 w-3.5" />
            <span>{evalMut.isPending ? tr.dryRunRunning : tr.dryRunRunBtn}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
