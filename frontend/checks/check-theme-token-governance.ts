import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  NON_DEFAULT_ACCENTS,
  REQUIRED_ACCENT_OVERRIDE_TOKENS,
  REQUIRED_GKIT_LIGHT_AND_DARK_TOKENS,
  checkThemeTokenGovernance as runGKitThemeTokenGovernance,
  type ThemeTokenViolation,
} from '@gewuyou/gkit-ui/checks'

export { NON_DEFAULT_ACCENTS, REQUIRED_ACCENT_OVERRIDE_TOKENS, type ThemeTokenViolation }

export const MERGERAIL_EXTRA_TOKENS = [
  '--app-chart-merged',
  '--app-chart-updates',
  '--app-chart-updates-soft',
  '--app-chart-updates-border',
  '--app-chart-ejected',
  '--app-chart-saved-ci',
  '--app-chart-timeout',
  '--app-chart-missing',
  '--app-chart-push',
  '--app-chart-rejected',
  '--app-chart-neutral',
  '--app-auth-card-bg',
  '--app-auth-card-border',
  '--app-auth-card-shadow',
] as const

export const REQUIRED_LIGHT_AND_DARK_TOKENS = [
  ...REQUIRED_GKIT_LIGHT_AND_DARK_TOKENS,
  ...MERGERAIL_EXTRA_TOKENS,
] as const

export function checkThemeTokenGovernance(frontendRoot: string): ThemeTokenViolation[] {
  return runGKitThemeTokenGovernance(frontendRoot, {
    includeGKitBaseTokens: true,
    extraRequiredTokens: MERGERAIL_EXTRA_TOKENS,
  })
}

const isMain =
  typeof process !== 'undefined' &&
  Boolean(process.argv[1]) &&
  path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)

if (isMain) {
  const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const violations = checkThemeTokenGovernance(frontendRoot)
  if (violations.length === 0) {
    console.log('✓ Theme token governance passed (0 violations)')
    process.exit(0)
  }
  console.error(`✗ Theme token governance failed with ${violations.length} violation(s):`)
  for (const v of violations) {
    console.error(`  [${v.rule}] ${v.file} — ${v.message}`)
  }
  process.exit(1)
}
