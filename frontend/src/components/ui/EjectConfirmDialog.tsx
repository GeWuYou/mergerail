import { useEffect, useState } from 'react'
import { AlertTriangle, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
} from '@/components/ui/controls'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export interface EjectTarget {
  full: string
  pr: number
}

interface EjectConfirmDialogProps {
  target: EjectTarget | null
  title?: string
  description?: string
  confirmLabel?: string
  cancelLabel?: string
  loading: boolean
  onClose: () => void
  onConfirm: (target: EjectTarget, reason?: string) => void
}

export function EjectConfirmDialog({
  target,
  title,
  description,
  confirmLabel,
  cancelLabel,
  loading,
  onClose,
  onConfirm,
}: EjectConfirmDialogProps) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const resolvedTitle = title ?? t.dashboard.ejectConfirmTitle
  const resolvedDescription = description ?? t.dashboard.ejectConfirmDesc
  const resolvedConfirmLabel = confirmLabel ?? t.dashboard.eject
  const resolvedCancelLabel = cancelLabel ?? t.status.cancel
  const [reason, setReason] = useState('')

  useEffect(() => {
    setReason('')
  }, [target?.full, target?.pr])

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (!target || loading) return
    const trimmed = reason.trim()
    onConfirm(target, trimmed || undefined)
  }

  return (
    <Dialog open={Boolean(target)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-md">
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <AlertTriangle className="h-4.5 w-4.5 text-[var(--app-danger)] shrink-0" aria-hidden="true" />
              <span>{resolvedTitle}</span>
            </DialogTitle>
            <DialogDescription>
              {target ? `${target.full}#${target.pr} — ${resolvedDescription}` : resolvedDescription}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-1.5">
            <Label htmlFor="eject-reason-input">{t.dashboard.ejectReasonLabel}</Label>
            <Input
              id="eject-reason-input"
              data-testid="eject-reason-input"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder={t.dashboard.ejectReasonPlaceholder}
              disabled={loading}
              maxLength={240}
            />
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={loading}>
              {resolvedCancelLabel}
            </Button>
            <Button type="submit" variant="danger" disabled={loading}>
              {loading && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />}
              <span>{resolvedConfirmLabel}</span>
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
