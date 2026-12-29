import { useRef } from 'react'
import { AppCheckbox, AppSelect, Button, DomainCard, Input, Label } from '@gewuyou/gkit-ui'
import { ArrowDown, ArrowUp, FlaskConical, Plus, SlidersHorizontal, Trash2 } from 'lucide-react'
import type { PolicyRule } from '@/api/client'
import type { getMessages } from '@/locales'
import { CsvListInput } from './CsvListInput'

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

export interface PolicyRulesEditorProps {
  rules: PolicyRule[]
  canWritePolicies: boolean
  t: Messages
  onChangeRules: (next: PolicyRule[]) => void
  embedded?: boolean
  onDryRunDraft?: () => void
}

export function PolicyRulesEditor({
  rules,
  canWritePolicies,
  t,
  onChangeRules,
  embedded = true,
  onDryRunDraft,
}: PolicyRulesEditorProps) {
  const tr = t.p2.rules
  const seqRef = useRef(0)
  const rowIdsRef = useRef<string[]>([])

  while (rowIdsRef.current.length < rules.length) {
    seqRef.current += 1
    rowIdsRef.current.push(`rule-row-${seqRef.current}`)
  }
  if (rowIdsRef.current.length > rules.length) {
    rowIdsRef.current.length = rules.length
  }

  function addRule() {
    seqRef.current += 1
    rowIdsRef.current.push(`rule-row-${seqRef.current}`)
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
    rowIdsRef.current.splice(idx, 1)
    onChangeRules(rules.filter((_, i) => i !== idx))
  }

  function moveRule(idx: number, delta: -1 | 1) {
    const target = idx + delta
    if (target < 0 || target >= rules.length) return
    const nextIds = [...rowIdsRef.current]
    const [movedId] = nextIds.splice(idx, 1)
    if (movedId) nextIds.splice(target, 0, movedId)
    rowIdsRef.current = nextIds
    const nextRules = [...rules]
    const [movedRule] = nextRules.splice(idx, 1)
    if (movedRule) nextRules.splice(target, 0, movedRule)
    onChangeRules(nextRules)
  }

  const actions = (
    <div className="flex flex-wrap items-center gap-2">
      {onDryRunDraft && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={rules.length === 0}
          data-testid="dry-run-draft-rules-btn"
          onClick={onDryRunDraft}
        >
          <FlaskConical className="h-3.5 w-3.5" />
          <span>{tr.dryRunDraftBtn}</span>
        </Button>
      )}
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
  )

  const content =
    rules.length === 0 ? (
      <p className="text-xs text-[var(--app-fg-muted)] m-0">{tr.empty}</p>
    ) : (
      <div className="space-y-3">
        {rules.map((rule, idx) => {
          const rowId = rowIdsRef.current[idx] ?? `rule-fallback-${idx}`
          return (
            <div
              key={rowId}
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
                <div className="inline-flex items-center gap-1">
                  <Button
                    type="button"
                    size="iconSm"
                    variant="ghost"
                    disabled={!canWritePolicies || idx === 0}
                    aria-label={`${tr.moveUp} ${rule.name || idx + 1}`}
                    onClick={() => moveRule(idx, -1)}
                  >
                    <ArrowUp className="h-4 w-4" />
                  </Button>
                  <Button
                    type="button"
                    size="iconSm"
                    variant="ghost"
                    disabled={!canWritePolicies || idx === rules.length - 1}
                    aria-label={`${tr.moveDown} ${rule.name || idx + 1}`}
                    onClick={() => moveRule(idx, 1)}
                  >
                    <ArrowDown className="h-4 w-4" />
                  </Button>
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
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <div className="space-y-1">
                  <Label htmlFor={`rule-branches-${idx}`}>{tr.branchesLabel}</Label>
                  <CsvListInput
                    id={`rule-branches-${idx}`}
                    disabled={!canWritePolicies}
                    values={rule.match.base_branches ?? []}
                    placeholder={tr.branchesPlaceholder}
                    className="font-mono text-xs"
                    onChangeValues={(base_branches) => updateRule(idx, { match: { ...rule.match, base_branches } })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-paths-${idx}`}>{tr.pathsLabel}</Label>
                  <CsvListInput
                    id={`rule-paths-${idx}`}
                    disabled={!canWritePolicies}
                    values={rule.match.paths ?? []}
                    placeholder={tr.pathsPlaceholder}
                    className="font-mono text-xs"
                    onChangeValues={(paths) => updateRule(idx, { match: { ...rule.match, paths } })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-labels-${idx}`}>{tr.labelsLabel}</Label>
                  <CsvListInput
                    id={`rule-labels-${idx}`}
                    disabled={!canWritePolicies}
                    values={rule.match.labels ?? []}
                    placeholder={tr.labelsPlaceholder}
                    className="font-mono text-xs"
                    onChangeValues={(labels) => updateRule(idx, { match: { ...rule.match, labels } })}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-owners-${idx}`}>{tr.codeownersLabel}</Label>
                  <CsvListInput
                    id={`rule-owners-${idx}`}
                    disabled={!canWritePolicies}
                    values={rule.match.codeowners ?? []}
                    placeholder={tr.codeownersPlaceholder}
                    className="font-mono text-xs"
                    onChangeValues={(codeowners) => updateRule(idx, { match: { ...rule.match, codeowners } })}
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
                  <CsvListInput
                    id={`rule-checks-${idx}`}
                    disabled={!canWritePolicies}
                    values={rule.actions.required_checks ?? []}
                    placeholder={tr.requiredChecksPlaceholder}
                    className="font-mono text-xs"
                    onChangeValues={(required_checks) =>
                      updateRule(idx, { actions: { ...rule.actions, required_checks } })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`rule-freeze-${idx}`}>{tr.freezeOverrideLabel}</Label>
                  <AppSelect
                    id={`rule-freeze-${idx}`}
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
          )
        })}
      </div>
    )

  if (!embedded) {
    return (
      <DomainCard title={tr.title} description={tr.desc} icon={SlidersHorizontal} actions={actions}>
        {content}
      </DomainCard>
    )
  }

  return (
    <div className="space-y-3 pt-4 border-t border-[var(--app-border)] min-w-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">{tr.title}</h3>
          <p className="text-xs text-[var(--app-fg-muted)] mt-0.5 m-0">{tr.desc}</p>
        </div>
        {actions}
      </div>
      {content}
    </div>
  )
}
