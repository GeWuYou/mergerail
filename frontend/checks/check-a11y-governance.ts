import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import {
  checkA11yFile as gkitCheckA11yFile,
  checkA11yGovernance as gkitCheckA11yGovernance,
  type A11yGovernanceOptions,
  type A11yRuleId,
  type A11yViolation,
} from '@gewuyou/gkit-ui/checks'

export type { A11yGovernanceOptions, A11yRuleId, A11yViolation }

const MERGERAIL_A11Y_OPTIONS: A11yGovernanceOptions = {
  buttonTags: ['button', 'Button'],
  forbidNestedTooltipProvider: true,
  tooltipProviderRootFiles: ['src/components/layout/AppShell.tsx', 'src/components/layout/AuthGate.tsx'],
}

export function checkA11yFile(
  relPath: string,
  content: string,
  options: A11yGovernanceOptions = MERGERAIL_A11Y_OPTIONS,
): A11yViolation[] {
  return gkitCheckA11yFile(relPath, content, options)
}

export function checkA11yGovernance(
  frontendRoot: string,
  options: A11yGovernanceOptions = MERGERAIL_A11Y_OPTIONS,
): A11yViolation[] {
  return gkitCheckA11yGovernance(frontendRoot, options)
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const violations = checkA11yGovernance(frontendRoot)
  if (violations.length === 0) {
    console.log('✓ A11y AST governance passed (0 violations)')
    process.exit(0)
  }
  console.error(`✗ A11y AST governance failed with ${violations.length} violation(s):`)
  for (const v of violations) {
    console.error(`  [${v.rule}] ${v.file}:${v.line} — ${v.message}`)
  }
  process.exit(1)
}
