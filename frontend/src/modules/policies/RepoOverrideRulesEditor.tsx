import { AppCheckbox, AppSelect, Button, Input, Label } from '@gewuyou/gkit-ui'
import { Plus, Trash2 } from 'lucide-react'
import type { PolicyRule } from '@/api/client'
import type { getMessages } from '@/locales'
import { csvToList } from './policyHelpers'

type Messages = ReturnType<typeof getMessages>

function toTriValue(val: boolean | null | undefined): 'inherit' | 'true' | 'false' {
  if (val === true) return 'true'
  if (val === false) return 'false'
  return 'inherit'
}

function fromTriValue(val: string): boolean | null {
  if (val === 'true') return true
  if (val === 'false') return false
  return null
}

export function RepoOverrideRulesEditor({
  rules,
  canWritePolicies,
  t,
  onChangeRules,
}: {
  rules: PolicyRule[]
  canWritePolicies: boolean
  t: Messages
  onChangeRules: (next: PolicyRule[]) => void
}) {
  const tr = t.p2.rules

  function addRule() {
    onChangeRules([
      ...rules,
      {
        name: `rule-${rules.length + 1}`,
        enabled: true,
        match: { base_branches: ['main'] },
        actions: { extra_approvals: 1 },
      },
    ])
  }

  function updateRule(idx: number, patch: Partial<PolicyRule>) {
    onChangeRules(rules.map((r, i) => (i === idx ? { ...r, ...patch } : r)))
  }

  function removeRule(idx: number) {
    onChangeRules(rules.filter((_, i) => i !== idx))
  }

  return (
    <div className="space-y-3 pt-4 border-t border-[var(--app-border)] min-w-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">{tr.title}</h3>
          <p className="text-xs text-[var(--app-fg-muted)] mt-0.5 m-0">{tr.desc}</p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!canWritePolicies}
          data-testid="add-policy-rule-btn"
          onClick={addRule}
        >
          <Plus className="h-3.5 w-3.5" />
          <span>{tr.addRule}</span>
        </Button>
      </div>

      {rules.length === 0 ? (
        <p className="text-xs text-[var(--app-fg-muted)] m-0">{tr.empty}</p>
      ) : (
        <div className="space-y-3">
          {rules.map((rule, idx) => (
            <div
              key={idx}
              data-testid={`policy-rule-row-${idx}`}
              className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3 space-y-2.5"
            >
              <div className="flex flex-wrap items-end justify-between gap-2">
                <div className="flex-1 min-w-[10rem] space-y-1">
                  <Label htmlFor={`rule-name-${idx}`}>{tr.nameLabel}</Label>
                  <Input
                    id={`rule-name-${idx}`}
                    disabled={!canWritePolicies}
                    value={rule.name}
                    placeholder={tr.namePlaceholder}
                    onChange={(e) => updateRule(idx, { name: e.target.value })}
                  />
                </div>
                <label className="inline-flex items-center gap-2 text-xs text-[var(--app-fg)] cursor-pointer pb-2">
                  <AppCheckbox
                    checked={rule.enabled !== false}
                    disabled={!canWritePolicies}
                    ariaLabel={tr.enabledLabel}
                    onCheckedChange={(v) => updateRule(idx, { enabled: v })}
                  />
                  <span>{tr.enabledLabel}</span>
                </label>
                <Button
                  type="button"
                  size="iconSm"
                  variant="ghost"
                  disabled={!canWritePolicies}
                  aria-label={`${tr.removeRule} ${rule.name || idx + 1}`}
                  className="text-[var(--app-danger)]"
                  onClick={() => removeRule(idx)}
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <div className="space-y-1">
                  <Label htmlFor={`rule-branches-${idx}`}>{tr.branchesLabel}</Label>
                  <Input
                    id={`rule-branches-${idx}`}
                    disabled={!canWritePolicies}
                    value={(rule.match.base_branches ?? []).join(', ')}
                    placeholder={tr.branchesPlaceholder}
                    className="font-mono text-xs"
                    onChange={(e) =>
                      updateRule(idx, { match: { ...rule.match, base_branches: csvToList(e.target.value) } })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-paths-${idx}`}>{tr.pathsLabel}</Label>
                  <Input
                    id={`rule-paths-${idx}`}
                    disabled={!canWritePolicies}
                    value={(rule.match.paths ?? []).join(', ')}
                    placeholder={tr.pathsPlaceholder}
                    className="font-mono text-xs"
                    onChange={(e) => updateRule(idx, { match: { ...rule.match, paths: csvToList(e.target.value) } })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-labels-${idx}`}>{tr.labelsLabel}</Label>
                  <Input
                    id={`rule-labels-${idx}`}
                    disabled={!canWritePolicies}
                    value={(rule.match.labels ?? []).join(', ')}
                    placeholder={tr.labelsPlaceholder}
                    onChange={(e) => updateRule(idx, { match: { ...rule.match, labels: csvToList(e.target.value) } })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-owners-${idx}`}>{tr.codeownersLabel}</Label>
                  <Input
                    id={`rule-owners-${idx}`}
                    disabled={!canWritePolicies}
                    value={(rule.match.codeowners ?? []).join(', ')}
                    placeholder={tr.codeownersPlaceholder}
                    className="font-mono text-xs"
                    onChange={(e) =>
                      updateRule(idx, { match: { ...rule.match, codeowners: csvToList(e.target.value) } })
                    }
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <div className="space-y-1">
                  <Label htmlFor={`rule-prio-${idx}`}>{tr.priorityLabel}</Label>
                  <Input
                    id={`rule-prio-${idx}`}
                    type="number"
                    min={0}
                    max={1000}
                    disabled={!canWritePolicies}
                    value={rule.actions.priority_weight ?? ''}
                    onChange={(e) =>
                      updateRule(idx, {
                        actions: {
                          ...rule.actions,
                          priority_weight: e.target.value.trim() === '' ? null : Number(e.target.value),
                        },
                      })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-lane-${idx}`}>{tr.laneLabel}</Label>
                  <Input
                    id={`rule-lane-${idx}`}
                    disabled={!canWritePolicies}
                    value={rule.actions.lane ?? ''}
                    placeholder={tr.lanePlaceholder}
                    onChange={(e) =>
                      updateRule(idx, { actions: { ...rule.actions, lane: e.target.value.trim() || undefined } })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-approvals-${idx}`}>{tr.extraApprovalsLabel}</Label>
                  <Input
                    id={`rule-approvals-${idx}`}
                    type="number"
                    min={0}
                    max={20}
                    disabled={!canWritePolicies}
                    value={rule.actions.extra_approvals ?? ''}
                    onChange={(e) =>
                      updateRule(idx, {
                        actions: {
                          ...rule.actions,
                          extra_approvals: e.target.value.trim() === '' ? null : Number(e.target.value),
                        },
                      })
                    }
                  />
                </div>
                <div className="space-y-1 sm:col-span-2">
                  <Label htmlFor={`rule-checks-${idx}`}>{tr.requiredChecksLabel}</Label>
                  <Input
                    id={`rule-checks-${idx}`}
                    disabled={!canWritePolicies}
                    value={(rule.actions.required_checks ?? []).join(', ')}
                    placeholder={tr.requiredChecksPlaceholder}
                    className="font-mono text-xs"
                    onChange={(e) =>
                      updateRule(idx, { actions: { ...rule.actions, required_checks: csvToList(e.target.value) } })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <Label>{tr.freezeOverrideLabel}</Label>
                  <AppSelect
                    layout="field"
                    disabled={!canWritePolicies}
                    value={toTriValue(rule.actions.freeze_override)}
                    ariaLabel={tr.freezeOverrideLabel}
                    onValueChange={(v) =>
                      updateRule(idx, { actions: { ...rule.actions, freeze_override: fromTriValue(v) } })
                    }
                    options={[
                      { value: 'inherit', label: t.policies.inheritGlobal },
                      { value: 'true', label: t.policies.optionTrue },
                      { value: 'false', label: t.policies.optionFalse },
                    ]}
                  />
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-3 pt-1">
                <label className="inline-flex items-center gap-2 text-xs text-[var(--app-fg)] cursor-pointer">
                  <AppCheckbox
                    checked={Boolean(rule.actions.auto_hold)}
                    disabled={!canWritePolicies}
                    ariaLabel={tr.autoHoldLabel}
                    onCheckedChange={(v) =>
                      updateRule(idx, { actions: { ...rule.actions, auto_hold: v ? true : null } })
                    }
                  />
                  <span>{tr.autoHoldLabel}</span>
                </label>
                {rule.actions.auto_hold && (
                  <Input
                    className="flex-1 min-w-[12rem]"
                    disabled={!canWritePolicies}
                    value={rule.actions.auto_hold_reason ?? ''}
                    placeholder={tr.autoHoldReasonPlaceholder}
                    onChange={(e) =>
                      updateRule(idx, {
                        actions: { ...rule.actions, auto_hold_reason: e.target.value || undefined },
                      })
                    }
                  />
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
