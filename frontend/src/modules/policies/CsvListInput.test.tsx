import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import type { PolicyRule, QueueLane } from '@/api/client'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { RepoOverrideLanesEditor } from './RepoOverrideLanesEditor'
import { RepoOverrideRulesEditor } from './RepoOverrideRulesEditor'

function RulesHarness({ onSubmitRules }: { onSubmitRules: (rules: PolicyRule[]) => void }) {
  const [rules, setRules] = useState<PolicyRule[]>([
    {
      name: 'rule-1',
      enabled: true,
      match: { base_branches: ['main'] },
      actions: { required_checks: ['ci/test'] },
    },
  ])
  return (
    <TooltipProvider>
      <form
        data-testid="rules-form"
        onSubmit={(e) => {
          e.preventDefault()
          onSubmitRules(rules)
        }}
      >
        <RepoOverrideRulesEditor rules={rules} canWritePolicies t={getMessages('en')} onChangeRules={setRules} />
        <button type="submit">Save</button>
      </form>
    </TooltipProvider>
  )
}

function LanesHarness({ onChange }: { onChange: (lanes: QueueLane[]) => void }) {
  const [lanes, setLanes] = useState<QueueLane[]>([{ name: 'frontend', paths: ['frontend/**'] }])
  return (
    <TooltipProvider>
      <RepoOverrideLanesEditor
        lanes={lanes}
        laneCarryGreen="inherit"
        canWritePolicies
        t={getMessages('en')}
        onChangeLanes={(next) => {
          setLanes(next)
          onChange(next)
        }}
        onChangeLaneCarryGreen={() => {}}
      />
    </TooltipProvider>
  )
}

describe('Controlled CSV inputs in RepoOverrideRulesEditor and RepoOverrideLanesEditor', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('preserves trailing commas while typing in RepoOverrideRulesEditor and commits on blur/submit', () => {
    const onSubmitRules = vi.fn()
    render(<RulesHarness onSubmitRules={onSubmitRules} />)

    const branchesInput = document.getElementById('rule-branches-0') as HTMLInputElement
    expect(branchesInput.value).toBe('main')

    fireEvent.focus(branchesInput)
    fireEvent.change(branchesInput, { target: { value: 'main, ' } })
    expect(branchesInput.value).toBe('main, ')

    fireEvent.change(branchesInput, { target: { value: 'main, release/*' } })
    expect(branchesInput.value).toBe('main, release/*')
    fireEvent.blur(branchesInput)

    const checksInput = document.getElementById('rule-checks-0') as HTMLInputElement
    fireEvent.focus(checksInput)
    fireEvent.change(checksInput, { target: { value: 'ci/test, lint, ' } })
    expect(checksInput.value).toBe('ci/test, lint, ')

    // Submit while checksInput still has an unblurred trailing comma draft.
    fireEvent.submit(screen.getByTestId('rules-form'))
    expect(onSubmitRules).toHaveBeenCalledTimes(1)
    const submitted = onSubmitRules.mock.calls[0]?.[0] as PolicyRule[]
    expect(submitted[0]?.match.base_branches).toEqual(['main', 'release/*'])
    expect(submitted[0]?.actions.required_checks).toEqual(['ci/test', 'lint'])
  })

  it('preserves trailing commas while typing in RepoOverrideLanesEditor and parses on blur', () => {
    const onChange = vi.fn()
    render(<LanesHarness onChange={onChange} />)

    const pathsInput = document.getElementById('ov-lane-paths-0') as HTMLInputElement
    expect(pathsInput.value).toBe('frontend/**')

    fireEvent.focus(pathsInput)
    fireEvent.change(pathsInput, { target: { value: 'frontend/**, ' } })
    expect(pathsInput.value).toBe('frontend/**, ')
    expect(onChange).not.toHaveBeenCalled()

    fireEvent.change(pathsInput, { target: { value: 'frontend/**, docs/**' } })
    fireEvent.blur(pathsInput)

    expect(onChange).toHaveBeenCalledWith([{ name: 'frontend', paths: ['frontend/**', 'docs/**'] }])
    expect(pathsInput.value).toBe('frontend/**, docs/**')
  })
})
