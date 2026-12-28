import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import {
  auditSelectLayoutSource,
  runSelectLayoutGovernance,
  type SelectLayoutViolation,
} from '@gewuyou/gkit-ui/checks'

export { auditSelectLayoutSource, runSelectLayoutGovernance, type SelectLayoutViolation }

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const violations = runSelectLayoutGovernance(frontendRoot)
  if (violations.length > 0) {
    console.error(`Select layout governance failed (${violations.length} violation(s)):`)
    for (const v of violations) {
      console.error(`  [${v.rule}] ${v.file}:${v.line} — ${v.message}`)
    }
    process.exit(1)
  }
  console.log('✓ Select layout governance passed (all <AppSelect> sites declare bounded semantic layout).')
}
