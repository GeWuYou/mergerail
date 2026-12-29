import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { comparePresentationSets } from '@gewuyou/gkit-ui/checks'
import { en } from '../src/locales/en'
import { NAMING_PRESENTATION_KEYS, NAMING_PRESENTATION_TABLES } from '../src/locales/namingPresentation'
import { RUNTIME_MESSAGE_CATALOGS } from '../src/locales/runtimeMessages'

export interface I18nViolation {
  rule:
    | 'catalog-key-parity'
    | 'placeholder-parity'
    | 'catalog-value-locale'
    | 'backend-presentation-parity'
    | 'unused-catalog-key'
  file: string
  line?: number
  message: string
}

interface BackendPresentationSnapshot {
  namingSlots: string[]
  namingPresets: string[]
  namingVariables: string[]
  namingErrorCodes: string[]
  refPrefixes: string[]
  registryStatuses: string[]
  candidateKinds: string[]
  frozenIdentifiers: string[]
  frozenIdentifierKinds: string[]
  runtimeMessageKeys: string[]
}

const HAN_RE = /[\u4e00-\u9fff]/
const SENTENCE_LATIN_RE = /[A-Za-z]{2,}(?:\s+[A-Za-z]{2,}){2,}/
const SKIP_DIRS = new Set(['node_modules', 'dist', 'generated', 'locales'])
const ZH_LATIN_ALLOWLIST = new Set([
  'MergeRail',
  'Conventional Commits',
  'MergeRail Default',
  'Fast-Forward Only',
  'Merge Commit',
  '.mergerail.toml',
])

const DYNAMIC_ENUM_PREFIXES: readonly string[] = [
  'apiErrors.',
  'userSources.',
  'webhookOutcomes.',
  'batchIncompatibility.',
  'queues.stackStateLabels.',
  'queues.diagnostics.reasons.',
  'queues.diagnostics.actions.',
  'events.kinds.',
  'audit.actorTypes.',
  'audit.categories.',
  'audit.actions.',
  'audit.results.',
  'settings.diagnostics.authModes.',
  'appearance.presets.',
  'dashboard.ejectCategories.',
  'policies.simulateSources.',
  'update.stages.',
  'settings.updates.events.',
  'settings.maintenance.logLevels.',
  'p1.dashboard.severityLabels.',
]

function extractPlaceholders(str: string): string[] {
  const out = new Set<string>()
  const re = /\{([A-Za-z0-9_]+)\}/g
  let m: RegExpExecArray | null
  while ((m = re.exec(str)) !== null) out.add(m[1])
  return [...out].sort()
}

export function checkCatalogPair(
  zhObj: Readonly<Record<string, unknown>>,
  enObj: Readonly<Record<string, unknown>>,
  label: string,
): I18nViolation[] {
  const violations: I18nViolation[] = []
  function walk(a: Readonly<Record<string, unknown>>, b: Readonly<Record<string, unknown>>, prefix: string) {
    const keys = new Set([...Object.keys(a), ...Object.keys(b)])
    for (const key of [...keys].sort()) {
      const fullKey = prefix ? `${prefix}.${key}` : key
      if (!Object.prototype.hasOwnProperty.call(a, key) || !Object.prototype.hasOwnProperty.call(b, key)) {
        violations.push({
          rule: 'catalog-key-parity',
          file: label,
          message: `Key "${fullKey}" missing in ${!Object.prototype.hasOwnProperty.call(a, key) ? 'zh-CN' : 'en'}.`,
        })
        continue
      }
      const va = a[key]
      const vb = b[key]
      if (typeof va === 'string' && typeof vb === 'string') {
        const pa = extractPlaceholders(va)
        const pb = extractPlaceholders(vb)
        if (pa.join(',') !== pb.join(',')) {
          violations.push({
            rule: 'placeholder-parity',
            file: label,
            message: `Placeholder mismatch for "${fullKey}": zh-CN={${pa.join(',')}} vs en={${pb.join(',')}}.`,
          })
        }
        if (HAN_RE.test(vb)) {
          violations.push({
            rule: 'catalog-value-locale',
            file: label,
            message: `English value for "${fullKey}" must not contain Han characters: "${vb}".`,
          })
        }
        const stripped = va.replace(/\{[^}]+\}/g, '').replace(/`[^`]+`/g, '').trim()
        if (stripped.length > 0 && !HAN_RE.test(stripped) && !ZH_LATIN_ALLOWLIST.has(stripped) && SENTENCE_LATIN_RE.test(stripped)) {
          violations.push({
            rule: 'catalog-value-locale',
            file: label,
            message: `zh-CN value for "${fullKey}" appears to be untranslated English prose: "${va}".`,
          })
        }
      } else if (va && vb && typeof va === 'object' && typeof vb === 'object' && !Array.isArray(va) && !Array.isArray(vb)) {
        walk(va as Record<string, unknown>, vb as Record<string, unknown>, fullKey)
      }
    }
  }
  walk(zhObj, enObj, '')
  return violations
}

export function checkSecondaryBackendPresentationParity(snapshot: BackendPresentationSnapshot): I18nViolation[] {
  const pairs: Array<[string, readonly string[], readonly string[]]> = [
    ['namingSlots', snapshot.namingSlots, NAMING_PRESENTATION_KEYS.namingSlots],
    ['namingPresets', snapshot.namingPresets, NAMING_PRESENTATION_KEYS.namingPresets],
    ['namingVariables', snapshot.namingVariables, NAMING_PRESENTATION_KEYS.namingVariables],
    ['namingErrorCodes', snapshot.namingErrorCodes, NAMING_PRESENTATION_KEYS.namingErrorCodes],
    ['refPrefixes', snapshot.refPrefixes, NAMING_PRESENTATION_KEYS.refPrefixes],
    ['registryStatuses', snapshot.registryStatuses, NAMING_PRESENTATION_KEYS.registryStatuses],
    ['candidateKinds', snapshot.candidateKinds, NAMING_PRESENTATION_KEYS.candidateKinds],
    ['frozenIdentifiers', snapshot.frozenIdentifiers, NAMING_PRESENTATION_KEYS.frozenIdentifiers],
    ['frozenIdentifierKinds', snapshot.frozenIdentifierKinds, NAMING_PRESENTATION_KEYS.frozenIdentifierKinds],
    ['runtimeMessageKeys', snapshot.runtimeMessageKeys, Object.keys(RUNTIME_MESSAGE_CATALOGS['zh-CN'])],
  ]
  const out: I18nViolation[] = []
  for (const [label, backend, frontend] of pairs) {
    for (const v of comparePresentationSets(label, backend, frontend, 'checks/backend-presentation.json')) {
      out.push({ rule: 'backend-presentation-parity', file: v.file, message: v.message })
    }
  }
  return out
}

function walkSourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) walkSourceFiles(full, out)
    else if (/\.(ts|tsx)$/.test(entry.name) && !/\.test\.(ts|tsx)$/.test(entry.name)) out.push(full)
  }
  return out
}

function collectLeafKeys(obj: Readonly<Record<string, unknown>>, prefix = '', out: string[] = []): string[] {
  for (const key of Object.keys(obj).sort()) {
    const full = prefix ? `${prefix}.${key}` : key
    const val = obj[key]
    if (val && typeof val === 'object' && !Array.isArray(val)) {
      collectLeafKeys(val as Record<string, unknown>, full, out)
    } else {
      out.push(full)
    }
  }
  return out
}

export function checkUnusedCatalogKeys(
  catalog: Readonly<Record<string, unknown>>,
  sources: readonly string[],
): I18nViolation[] {
  const combined = sources.join('\n')
  const violations: I18nViolation[] = []
  for (const fullKey of collectLeafKeys(catalog)) {
    if (DYNAMIC_ENUM_PREFIXES.some((prefix) => fullKey.startsWith(prefix))) continue
    const leaf = fullKey.split('.').pop() ?? fullKey
    const escaped = leaf.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    const refRe = new RegExp(`(?:\\.|["'\`])${escaped}(?:\\b|["'\`])`)
    if (!refRe.test(combined)) {
      violations.push({
        rule: 'unused-catalog-key',
        file: 'src/locales/en.ts',
        message: `Unused catalog key "${fullKey}" is never referenced in non-locale src/ files.`,
      })
    }
  }
  return violations
}

export function runI18nGovernance(frontendRoot: string): I18nViolation[] {
  const violations: I18nViolation[] = []
  violations.push(
    ...checkCatalogPair(
      RUNTIME_MESSAGE_CATALOGS['zh-CN'],
      RUNTIME_MESSAGE_CATALOGS.en,
      'src/locales/runtime/{zh-CN,en}.ts',
    ),
  )
  for (const [name, table] of Object.entries(NAMING_PRESENTATION_TABLES)) {
    violations.push(
      ...checkCatalogPair(
        table['zh-CN'] as Record<string, unknown>,
        table.en as Record<string, unknown>,
        `src/locales/namingPresentation.ts#${name}`,
      ),
    )
  }
  const snapshotPath = path.join(frontendRoot, 'checks', 'backend-presentation.json')
  const snapshot = JSON.parse(fs.readFileSync(snapshotPath, 'utf8')) as BackendPresentationSnapshot
  violations.push(...checkSecondaryBackendPresentationParity(snapshot))

  const nonLocaleSources = walkSourceFiles(path.join(frontendRoot, 'src')).map((f) => fs.readFileSync(f, 'utf8'))
  violations.push(...checkUnusedCatalogKeys(en, nonLocaleSources))
  return violations
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const violations = runI18nGovernance(frontendRoot)
  if (violations.length > 0) {
    console.error(`i18n secondary governance failed (${violations.length} violation(s)):`)
    for (const v of violations) {
      console.error(`  [${v.rule}] ${v.file}${v.line ? `:${v.line}` : ''} — ${v.message}`)
    }
    process.exit(1)
  }
  console.log('✓ i18n secondary governance passed (runtime messages, naming presentation & unused-key check).')
}
