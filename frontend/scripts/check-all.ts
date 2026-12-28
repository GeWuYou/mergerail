import os from 'node:os'
import path from 'node:path'

interface CheckResult {
  script: string
  exitCode: number
  stdout: string
  stderr: string
  durationMs: number
}

const frontendDir = path.resolve(import.meta.dir, '..')

const staticChecks = [
  'typecheck',
  'lint',
  'format:check',
  'stylelint',
  'deadcode:check',
  'dupcode:check',
  'theme-tokens:check',
  'design-tokens:check',
  'governance:check',
  'a11y:check',
  'skeleton:check',
  'scrollbar:check',
  'select-layout:check',
  'i18n:check',
  'boundaries:check',
  'file-size:check',
  'event-parity:check',
  'identifiers:check',
] as const

const buildAndTestChecks = ['test', 'build:vite'] as const
const postBuildChecks = ['mock-exclusion:check', 'performance:check'] as const

async function runScript(script: string): Promise<CheckResult> {
  const started = performance.now()
  const proc = Bun.spawn(['bun', 'run', script], {
    cwd: frontendDir,
    stdout: 'pipe',
    stderr: 'pipe',
  })
  const [stdout, stderr, exitCode] = await Promise.all([
    new Response(proc.stdout).text(),
    new Response(proc.stderr).text(),
    proc.exited,
  ])
  return {
    script,
    exitCode,
    stdout,
    stderr,
    durationMs: Math.round(performance.now() - started),
  }
}

async function runPool(scripts: readonly string[], concurrency: number): Promise<CheckResult[]> {
  const results: CheckResult[] = new Array(scripts.length)
  let nextIndex = 0
  const workerCount = Math.max(1, Math.min(concurrency, scripts.length))

  await Promise.all(
    Array.from({ length: workerCount }, async () => {
      while (true) {
        const index = nextIndex
        nextIndex += 1
        if (index >= scripts.length) {
          return
        }
        const script = scripts[index]
        const res = await runScript(script)
        results[index] = res
        const status = res.exitCode === 0 ? 'PASS' : 'FAIL'
        console.log(`[${status}] ${res.script} (${res.durationMs}ms)`)
      }
    }),
  )
  return results
}

function reportFailures(results: readonly CheckResult[]): boolean {
  const failed = results.filter((r) => r.exitCode !== 0)
  for (const item of failed) {
    console.error(`\n--- FAILED: bun run ${item.script} (exit ${item.exitCode}) ---`)
    if (item.stdout.trim()) {
      console.error(item.stdout.trimEnd())
    }
    if (item.stderr.trim()) {
      console.error(item.stderr.trimEnd())
    }
  }
  return failed.length > 0
}

const totalStarted = performance.now()
const maxWorkers = Math.max(2, Math.min(4, os.availableParallelism()))

const staticResults = await runPool(staticChecks, maxWorkers)
if (reportFailures(staticResults)) {
  process.exit(1)
}

const buildTestResults = await runPool(buildAndTestChecks, 2)
if (reportFailures(buildTestResults)) {
  process.exit(1)
}

const postResults = await runPool(postBuildChecks, 2)
if (reportFailures(postResults)) {
  process.exit(1)
}

const totalMs = Math.round(performance.now() - totalStarted)
console.log(
  `All ${staticChecks.length + buildAndTestChecks.length + postBuildChecks.length} frontend checks passed in ${(totalMs / 1000).toFixed(2)}s.`,
)
