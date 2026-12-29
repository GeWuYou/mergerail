import { AppSelect, Button, Input, Label } from '@gewuyou/gkit-ui'
import { Plus, Trash2 } from 'lucide-react'
import type { QueueLane } from '@/api/client'
import type { getMessages } from '@/locales'
import type { TriSelectValue } from './useRepoOverrideForm'

type Messages = ReturnType<typeof getMessages>

export function RepoOverrideLanesEditor({
  lanes,
  laneCarryGreen,
  canWritePolicies,
  t,
  onChangeLanes,
  onChangeLaneCarryGreen,
}: {
  lanes: QueueLane[]
  laneCarryGreen: TriSelectValue
  canWritePolicies: boolean
  t: Messages
  onChangeLanes: (next: QueueLane[]) => void
  onChangeLaneCarryGreen: (next: TriSelectValue) => void
}) {
  function handleAddLane() {
    onChangeLanes([...lanes, { name: `lane-${lanes.length + 1}`, paths: [] }])
  }

  function updateLane(idx: number, patch: Partial<QueueLane>) {
    onChangeLanes(lanes.map((lane, i) => (i === idx ? { ...lane, ...patch } : lane)))
  }

  function removeLane(idx: number) {
    onChangeLanes(lanes.filter((_, i) => i !== idx))
  }

  return (
    <div className="space-y-3 pt-4 border-t border-[var(--app-border)] min-w-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
            {t.p1.policies.lanesTitle}
          </h3>
          <p className="text-xs text-[var(--app-fg-muted)] mt-0.5 m-0">{t.p1.policies.lanesDesc}</p>
        </div>
        <Button type="button" size="sm" variant="outline" disabled={!canWritePolicies} onClick={handleAddLane}>
          <Plus className="h-3.5 w-3.5" />
          <span>{t.p1.policies.lanesAdd}</span>
        </Button>
      </div>

      <div className="space-y-1.5 max-w-sm">
        <Label>{t.p1.policies.laneCarryGreen}</Label>
        <AppSelect
          layout="field"
          value={laneCarryGreen}
          disabled={!canWritePolicies}
          ariaLabel={t.p1.policies.laneCarryGreen}
          onValueChange={(v) => onChangeLaneCarryGreen(v as TriSelectValue)}
          options={[
            { value: 'inherit', label: t.policies.inheritGlobal },
            { value: 'true', label: t.policies.optionTrue },
            { value: 'false', label: t.policies.optionFalse },
          ]}
        />
      </div>

      {lanes.length === 0 ? (
        <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.p1.policies.lanesEmpty}</p>
      ) : (
        <div className="space-y-2.5">
          {lanes.map((lane, idx) => (
            <div
              key={idx}
              data-testid={`repo-lane-row-${idx}`}
              className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3 grid grid-cols-1 sm:grid-cols-[10rem_1fr_auto] gap-2.5 items-end"
            >
              <div className="space-y-1">
                <Label htmlFor={`ov-lane-name-${idx}`}>{t.p1.policies.laneNameLabel}</Label>
                <Input
                  id={`ov-lane-name-${idx}`}
                  disabled={!canWritePolicies}
                  value={lane.name}
                  placeholder={t.p1.policies.laneNamePlaceholder}
                  onChange={(e) => updateLane(idx, { name: e.target.value })}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`ov-lane-paths-${idx}`}>{t.p1.policies.lanePathsLabel}</Label>
                <Input
                  id={`ov-lane-paths-${idx}`}
                  disabled={!canWritePolicies}
                  value={lane.paths.join(', ')}
                  placeholder={t.p1.policies.lanePathsPlaceholder}
                  className="font-mono text-xs"
                  onChange={(e) =>
                    updateLane(idx, {
                      paths: e.target.value
                        .split(',')
                        .map((s) => s.trim())
                        .filter(Boolean),
                    })
                  }
                />
              </div>
              <Button
                type="button"
                size="iconSm"
                variant="ghost"
                disabled={!canWritePolicies}
                aria-label={`${t.p1.policies.laneRemove} ${lane.name || idx + 1}`}
                className="text-[var(--app-danger)]"
                onClick={() => removeLane(idx)}
              >
                <Trash2 className="h-4 w-4" />
              </Button>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
