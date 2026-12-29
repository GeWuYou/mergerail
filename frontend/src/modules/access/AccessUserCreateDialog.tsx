import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  AppSelect,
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
  Switch,
} from '@gewuyou/gkit-ui'
import { UserPlus } from 'lucide-react'
import { api } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import type { RoleOption } from './AccessUsersParts'

export function AccessUserCreateDialog({
  open,
  onOpenChange,
  locale,
  roleOptions,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  locale: Locale
  roleOptions: readonly RoleOption[]
}) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const qc = useQueryClient()

  const defaultRole = roleOptions.find((r) => r.value === 'viewer')?.value ?? roleOptions[0]?.value ?? 'viewer'
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [email, setEmail] = useState('')
  const [role, setRole] = useState(defaultRole)
  const [disabled, setDisabled] = useState(false)

  const createMut = useMutation({
    mutationFn: () =>
      api.createUser({
        username: username.trim(),
        display_name: displayName.trim() || undefined,
        email: email.trim() || undefined,
        role: role || defaultRole,
        disabled,
      }),
    onSuccess: (created) => {
      showToast('success', t.access.userCreatedToast.replace('{user}', created.username))
      setUsername('')
      setDisplayName('')
      setEmail('')
      setRole(defaultRole)
      setDisabled(false)
      onOpenChange(false)
      void qc.invalidateQueries({ queryKey: ['access-users'] })
      void qc.invalidateQueries({ queryKey: ['roles'] })
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!username.trim()) return
    createMut.mutate()
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent scrollable={false} stickyLayout className="sm:w-[min(94vw,30rem)]">
        <DialogHeader sticky>
          <DialogTitle>{t.access.createUserTitle}</DialogTitle>
          <DialogDescription>{t.access.createUserDesc}</DialogDescription>
        </DialogHeader>

        <form id="create-user-form" onSubmit={handleSubmit}>
          <DialogBody>
            <div className="space-y-3.5">
              <div className="space-y-1.5">
                <Label htmlFor="create-user-username">{t.access.createUserUsername}</Label>
                <Input
                  id="create-user-username"
                  required
                  value={username}
                  placeholder={t.access.createUserUsernamePlaceholder}
                  onChange={(e) => setUsername(e.target.value)}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="create-user-display-name">{t.access.createUserDisplayName}</Label>
                <Input
                  id="create-user-display-name"
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="create-user-email">{t.access.createUserEmail}</Label>
                <Input id="create-user-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="create-user-role">{t.access.colRole}</Label>
                <AppSelect
                  id="create-user-role"
                  layout="field"
                  value={role}
                  ariaLabel={t.access.colRole}
                  onValueChange={setRole}
                  options={[...roleOptions]}
                />
              </div>
              <label className="inline-flex items-center gap-2 text-xs text-[var(--app-fg)] cursor-pointer">
                <Switch
                  checked={!disabled}
                  aria-label={t.access.colStatus}
                  onCheckedChange={(enabled) => setDisabled(!enabled)}
                />
                <span>{disabled ? t.access.disabled : t.access.enabled}</span>
              </label>
            </div>
          </DialogBody>

          <DialogFooter sticky>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t.status.cancel}
            </Button>
            <Button
              type="submit"
              disabled={!username.trim() || createMut.isPending}
              data-testid="create-user-submit-btn"
            >
              <UserPlus className="h-3.5 w-3.5" />
              <span>{createMut.isPending ? t.access.createUserSubmitting : t.access.createUserSubmit}</span>
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
