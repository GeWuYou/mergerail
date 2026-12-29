import { AppCheckbox, Input, Label } from '@gewuyou/gkit-ui'
import type { NotificationChannelKind } from '@/api/client'
import type { getMessages } from '@/locales'

type Messages = ReturnType<typeof getMessages>

export function NotificationChannelAdvancedFields({
  kind,
  dedupWindowSec,
  cooldownSec,
  digestIntervalSec,
  chatopsInteractive,
  t,
  onChangeDedupWindowSec,
  onChangeCooldownSec,
  onChangeDigestIntervalSec,
  onChangeChatopsInteractive,
}: {
  kind: NotificationChannelKind
  dedupWindowSec: string
  cooldownSec: string
  digestIntervalSec: string
  chatopsInteractive: boolean
  t: Messages
  onChangeDedupWindowSec: (v: string) => void
  onChangeCooldownSec: (v: string) => void
  onChangeDigestIntervalSec: (v: string) => void
  onChangeChatopsInteractive: (v: boolean) => void
}) {
  const tp = t.p2.chatops
  const supportsInteractive = kind === 'slack' || kind === 'feishu'

  return (
    <div className="space-y-3 pt-2 border-t border-[var(--app-border)]">
      <div className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">{tp.advancedTitle}</div>
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div className="space-y-1">
          <Label htmlFor="notify-ch-dedup">{tp.dedupWindowSec}</Label>
          <Input
            id="notify-ch-dedup"
            type="number"
            min={0}
            max={86400}
            value={dedupWindowSec}
            placeholder="0"
            onChange={(e) => onChangeDedupWindowSec(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="notify-ch-cooldown">{tp.cooldownSec}</Label>
          <Input
            id="notify-ch-cooldown"
            type="number"
            min={0}
            max={86400}
            value={cooldownSec}
            placeholder="0"
            onChange={(e) => onChangeCooldownSec(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="notify-ch-digest">{tp.digestIntervalSec}</Label>
          <Input
            id="notify-ch-digest"
            type="number"
            min={0}
            max={86400}
            value={digestIntervalSec}
            placeholder="0"
            onChange={(e) => onChangeDigestIntervalSec(e.target.value)}
          />
        </div>
      </div>

      {supportsInteractive && (
        <label className="inline-flex items-center gap-2 text-xs text-[var(--app-fg)] cursor-pointer select-none">
          <AppCheckbox
            checked={chatopsInteractive}
            ariaLabel={tp.interactiveLabel}
            onCheckedChange={onChangeChatopsInteractive}
          />
          <span>{tp.interactiveLabel}</span>
        </label>
      )}
    </div>
  )
}
