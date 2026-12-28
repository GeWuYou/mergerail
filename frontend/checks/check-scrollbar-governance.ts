import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import {
  auditIndexCssRootLock,
  auditScrollbarSource,
  runScrollbarGovernance,
  type ScrollbarViolation,
} from '@gewuyou/gkit-ui/checks'

export { auditIndexCssRootLock, auditScrollbarSource, runScrollbarGovernance, type ScrollbarViolation }

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const violations = runScrollbarGovernance(frontendRoot)
  if (violations.length > 0) {
    console.error(`Scrollbar governance failed (${violations.length} violation(s)):`)
    for (const v of violations) {
      console.error(`  [${v.rule}] ${v.file}:${v.line} — ${v.message}`)
    }
    process.exit(1)
  }
  console.log('✓ Scrollbar governance passed (root locked, all scroll areas unified on <AppScrollArea>).')
}
