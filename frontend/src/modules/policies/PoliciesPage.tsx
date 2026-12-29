import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Cpu, FlaskConical, FolderCog, Play, Sliders } from 'lucide-react'
import { Button, PageHeader, Tabs, TabsContent, TabsList, TabsTrigger, useUnsavedChanges } from '@gewuyou/gkit-ui'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { GlobalPolicyTab } from './GlobalPolicyTab'
import { parsePoliciesTab } from './policyHelpers'
import { PolicyRulesDryRunDialog } from './PolicyRulesDryRunDialog'
import { PolicySimulatorDialog } from './PolicySimulatorDialog'
import { RepoOverridesTab } from './RepoOverridesTab'
import { RunnerPoolsTab } from './RunnerPoolsTab'

export function PoliciesPage() {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const { can } = useAuthCapabilities()
  const { hasUnsavedChanges, confirmNavigation } = useUnsavedChanges()
  const canWritePolicies = can('policies.write')
  const [searchParams, setSearchParams] = useSearchParams()
  const [simulatorOpen, setSimulatorOpen] = useState(false)
  const [rulesDryRunOpen, setRulesDryRunOpen] = useState(false)
  const activeTab = parsePoliciesTab(searchParams.get('tab'))

  function applyTabChange(nextTab: string) {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (nextTab === 'global') next.delete('tab')
        else next.set('tab', nextTab)
        return next
      },
      { replace: true },
    )
  }

  function handleTabChange(nextTab: string) {
    if (nextTab === activeTab) return
    if (!hasUnsavedChanges) {
      applyTabChange(nextTab)
      return
    }
    void confirmNavigation().then((ok) => {
      if (ok) applyTabChange(nextTab)
    })
  }

  return (
    <div className="min-w-0 space-y-4 sm:space-y-6">
      <PageHeader
        title={t.policies.title}
        description={t.policies.subtitle}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              data-testid="open-policy-rules-eval-btn"
              onClick={() => setRulesDryRunOpen(true)}
            >
              <FlaskConical className="h-3.5 w-3.5" />
              <span>{t.p2.rules.dryRunBtn}</span>
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              data-testid="open-policy-simulator-btn"
              onClick={() => setSimulatorOpen(true)}
            >
              <Play className="h-3.5 w-3.5" />
              <span>{t.policies.simulateBtn}</span>
            </Button>
          </div>
        }
      />

      <Tabs value={activeTab} onValueChange={handleTabChange} className="space-y-4 sm:space-y-5">
        <TabsList>
          <TabsTrigger value="global">
            <Sliders className="h-4 w-4" />
            <span>{t.policies.globalTab}</span>
          </TabsTrigger>
          <TabsTrigger value="pools">
            <Cpu className="h-4 w-4" />
            <span>{t.policies.poolsTab}</span>
          </TabsTrigger>
          <TabsTrigger value="repos">
            <FolderCog className="h-4 w-4" />
            <span>{t.policies.reposTab}</span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="global">
          <GlobalPolicyTab canWritePolicies={canWritePolicies} />
        </TabsContent>

        <TabsContent value="pools">
          <RunnerPoolsTab canWritePolicies={canWritePolicies} />
        </TabsContent>

        <TabsContent value="repos">
          <RepoOverridesTab canWritePolicies={canWritePolicies} />
        </TabsContent>
      </Tabs>

      <PolicySimulatorDialog open={simulatorOpen} onOpenChange={setSimulatorOpen} />
      <PolicyRulesDryRunDialog open={rulesDryRunOpen} onOpenChange={setRulesDryRunOpen} />
    </div>
  )
}
