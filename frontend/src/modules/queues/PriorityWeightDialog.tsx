import { useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  AppFormValidationFeedback,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
} from '@gewuyou/gkit-ui'
import { SlidersHorizontal } from 'lucide-react'
import { resolveApiErrorMessage } from '@/api/clientError'
import { p2Api } from '@/api/p2'
import { splitRepoPath } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export interface PriorityAdjustTarget {
  repo: string
  pr: number
  currentWeight: number
}

const TIER_PRESETS = [
  { tier: 'urgent', weight: 0 },
  { tier: 'high', weight: 10 },
  { tier: 'normal', weight: 50 },
  { tier: 'low', weight: 80 },
] as const

export function PriorityWeightDialog({
  target,
  locale,
  onClose,
  onUpdated,
}: {
  target: PriorityAdjustTarget | null
  locale: Locale
  onClose: () => void
  onUpdated: () => void
}) {
  const t = getMessages(locale)
  const pw = t.wave3.priorityAdjust
  const showToast = useUIStore((s) => s.showToast)
  const qc = useQueryClient()

  const [weightText, setWeightText] = useState('50')
  const [selectedTier, setSelectedTier] = useState<'urgent' | 'high' | 'normal' | 'low' | undefined>(undefined)
  const [validationError, setValidationError] = useState<string | null>(null)

  useEffect(() => {
    if (target) {
      setWeightText(String(target.currentWeight))
      setSelectedTier(undefined)
      setValidationError(null)
    }
  }, [target])

  const mutate = useMutation({
    mutationFn: ({ weight, tier }: { weight: number; tier?: 'urgent' | 'high' | 'normal' | 'low' }) => {
      if (!target) return Promise.reject(new Error(t.policies.invalidRepoFormat))
      const parsed = splitRepoPath(target.repo)
      if (!parsed) return Promise.reject(new Error(t.policies.invalidRepoFormat))
      return p2Api.setPullRequestPriority(parsed.owner, parsed.repo, target.pr, { weight, tier })
    },
    onSuccess: (_res, vars) => {
      showToast(
        'success',
        pw.updatedToast.replace('{pr}', String(target?.pr ?? '')).replace('{weight}', String(vars.weight)),
      )
      void qc.invalidateQueries({ queryKey: ['queues'] })
      onUpdated()
      onClose()
    },
    onError: (err: Error) => {
      showToast('error', resolveApiErrorMessage(err, t.apiErrors))
    },
  })

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    const num = Number.parseInt(weightText.trim(), 10)
    if (!Number.isFinite(num) || num < 0 || num > 1000) {
      setValidationError(pw.rangeError)
      return
    }
    setValidationError(null)
    mutate.mutate({ weight: num, tier: selectedTier })
  }

  const tierLabels = {
    urgent: pw.tierUrgent,
    high: pw.tierHigh,
    normal: pw.tierNormal,
    low: pw.tierLow,
  }

  return (
    <Dialog
      open={Boolean(target)}
      onOpenChange={(open) => {
        if (!open && !mutate.isPending) onClose()
      }}
    >
      <DialogContent className="sm:max-w-sm" data-testid="priority-weight-dialog">
        <DialogHeader>
          <DialogTitle>{pw.dialogTitle}</DialogTitle>
          <DialogDescription>
            {target ? pw.dialogDesc.replace('{repo}', target.repo).replace('{pr}', String(target.pr)) : ''}
          </DialogDescription>
        </DialogHeader>

        <form id="priority-weight-form" onSubmit={handleSubmit} className="space-y-3.5">
          <div className="space-y-1.5">
            <Label>{pw.presetsLabel}</Label>
            <div className="grid grid-cols-2 gap-1.5">
              {TIER_PRESETS.map((preset) => (
                <Button
                  key={preset.tier}
                  type="button"
                  size="sm"
                  variant={weightText === String(preset.weight) ? 'secondary' : 'outline'}
                  data-testid={`priority-preset-${preset.tier}`}
                  onClick={() => {
                    setWeightText(String(preset.weight))
                    setSelectedTier(preset.tier)
                    setValidationError(null)
                  }}
                >
                  <span>{tierLabels[preset.tier]}</span>
                  <span className="font-mono text-xs opacity-75">({preset.weight})</span>
                </Button>
              ))}
            </div>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="priority-weight-input">{pw.weightLabel}</Label>
            <Input
              id="priority-weight-input"
              type="number"
              min={0}
              max={1000}
              value={weightText}
              onChange={(e) => {
                setWeightText(e.target.value)
                setSelectedTier(undefined)
                if (validationError) setValidationError(null)
              }}
              aria-invalid={validationError ? true : undefined}
              className="font-mono"
            />
            <p className="text-xs text-[var(--app-fg-muted)] m-0">{pw.weightHint}</p>
            {validationError && <AppFormValidationFeedback error={validationError} fieldId="priority-weight-input" />}
          </div>
        </form>

        <DialogFooter>
          <Button type="button" variant="outline" size="sm" onClick={onClose} disabled={mutate.isPending}>
            {t.status.cancel}
          </Button>
          <Button type="submit" form="priority-weight-form" size="sm" disabled={mutate.isPending}>
            <SlidersHorizontal className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{pw.submitBtn}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
