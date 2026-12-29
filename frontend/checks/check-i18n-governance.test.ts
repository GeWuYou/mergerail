import { describe, expect, it } from 'vitest'
import { checkCatalogPair, checkSecondaryBackendPresentationParity } from './check-i18n-governance'

describe('check-i18n-governance (secondary naming + runtime catalogs)', () => {
  it('enforces placeholder parity and locale purity on catalog pairs', () => {
    expect(checkCatalogPair({ a: '你好 {name}' }, { a: 'Hello {name}' }, 'test')).toEqual([])
    expect(checkCatalogPair({ a: '你好 {name}' }, { a: 'Hello' }, 'test').some((v) => v.rule === 'placeholder-parity')).toBe(
      true,
    )
    expect(
      checkCatalogPair({ a: 'Hello world from backend' }, { a: 'Hello world from backend' }, 'test').some(
        (v) => v.rule === 'catalog-value-locale',
      ),
    ).toBe(true)
    expect(
      checkCatalogPair({ a: '你好' }, { a: '你好' }, 'test').some((v) => v.rule === 'catalog-value-locale'),
    ).toBe(true)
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
