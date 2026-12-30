import { describe, expect, it } from 'vitest'
import { checkNamingPresentationParity, checkSecondaryBackendPresentationParity } from './check-i18n-governance'

describe('check-i18n-governance (secondary naming + backend snapshot parity)', () => {
  it('delegates naming presentation table parity to @gewuyou/gkit-ui checkI18nParity', () => {
    expect(checkNamingPresentationParity()).toEqual([])
  })

  it('delegates secondary snapshot comparison to @gewuyou/gkit-ui comparePresentationSets', () => {
    const violations = checkSecondaryBackendPresentationParity({
      namingSlots: ['candidate_pr_title'],
      namingPresets: [],
      namingVariables: [],
      namingErrorCodes: [],
      refPrefixes: [],
      registryStatuses: [],
      candidateKinds: [],
      frozenIdentifiers: [],
      frozenIdentifierKinds: [],
      runtimeMessageKeys: [],
    })
    expect(violations.some((v) => v.rule === 'backend-presentation-parity')).toBe(true)
  })
})
