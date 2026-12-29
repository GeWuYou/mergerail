import { useQuery } from '@tanstack/react-query'
import { Bell } from 'lucide-react'
import { api, type SystemUpdateChannel } from '@/api/client'
import { AppSelect, DomainCard, Label, SettingSwitchList } from '@gewuyou/gkit-ui'
import { UpdaterSidecarSelfUpdateBanner } from '@/components/layout/UpdaterSidecarSelfUpdateBanner'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

interface UpdatesSettingsCardProps {
  updateCheckEnabled: boolean
  updateCleanupOldArtifacts: boolean
  updateChannel: SystemUpdateChannel
  onChange: (patch: {
    update_check_enabled?: boolean
    update_cleanup_old_artifacts?: boolean
    update_channel?: SystemUpdateChannel
  }) => void
}

export function UpdatesSettingsCard({
  updateCheckEnabled,
  updateCleanupOldArtifacts,
  updateChannel,
  onChange,
}: UpdatesSettingsCardProps) {
  const { locale } = useUIStore()
  const t = getMessages(locale)
  const { can } = useAuthCapabilities()
  const canUpdateSystem = can('system.update')
  const { data: updateInfo } = useQuery({
    queryKey: ['system-update'],
    queryFn: api.getSystemUpdate,
    retry: false,
  })

  return (
    <DomainCard title={t.settings.sections.updates} description={t.settings.sections.updatesDesc} icon={Bell}>
      <div className="space-y-4">
        <UpdaterSidecarSelfUpdateBanner
          updateInfo={updateInfo}
          canUpdateSystem={canUpdateSystem}
          cleanupOldArtifacts={updateCleanupOldArtifacts}
          showSyncedCard
        />
        <SettingSwitchList
          items={[
            {
              id: 'settings-update-check-enabled',
              label: t.settings.updates.updateCheckEnabled,
              description: t.settings.updates.updateCheckHint,
              checked: updateCheckEnabled,
              onCheckedChange: (v) => onChange({ update_check_enabled: v }),
            },
            {
              id: 'settings-cleanup-old-artifacts',
              label: t.settings.updates.cleanupOldArtifacts,
              description: t.settings.updates.cleanupOldArtifactsHint,
              checked: updateCleanupOldArtifacts,
              onCheckedChange: (v) => onChange({ update_cleanup_old_artifacts: v }),
            },
          ]}
        />
        <div className="space-y-1.5">
          <Label>{t.settings.updates.updateChannel}</Label>
          <AppSelect
            layout="field"
            value={updateChannel}
            ariaLabel={t.settings.updates.updateChannel}
            onValueChange={(v) => onChange({ update_channel: v as SystemUpdateChannel })}
            options={[
              { value: 'stable', label: t.settings.updates.channelStable },
              { value: 'prerelease', label: t.settings.updates.channelPrerelease },
            ]}
          />
        </div>
      </div>
    </DomainCard>
  )
}
