import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  checkSkeletonFile,
  checkSkeletonGovernance,
  type SkeletonRuleId,
  type SkeletonViolation,
} from '@gewuyou/gkit-ui/checks'

export { checkSkeletonFile, checkSkeletonGovernance, type SkeletonRuleId, type SkeletonViolation }

const isMain =
  typeof process !== 'undefined' &&
  Boolean(process.argv[1]) &&
  path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)

if (isMain) {
  const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const violations = checkSkeletonGovernance(frontendRoot)
  if (violations.length === 0) {
    console.log('✓ Skeleton governance passed (shared <Skeleton /> with data-slot="skeleton", 0 violations)')
    process.exit(0)
  }
  console.error(`✗ Skeleton governance failed with ${violations.length} violation(s):`)
  for (const v of violations) {
    const loc = v.line ? `${v.file}:${v.line}` : v.file
    console.error(`  [${v.rule}] ${loc} — ${v.message}`)
  }
  process.exit(1)
}
