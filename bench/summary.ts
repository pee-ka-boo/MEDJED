import { pathToFileURL } from 'node:url'
import { readFileSync } from 'node:fs'
import assert from 'node:assert/strict'

export const arms = ['one_bundle', 'four_serial', 'four_width_two', 'four_width_four', 'eight_repeat_width_four'] as const

export interface ArmSummary {
  calls: number
  width: number
  pairs: number
  unique_pairs: number
  accepted: number
  samples_ms: number[]
  median_ms: number
  p95_ms: number
}

export interface ControlResult {
  ms: number
  accepted: boolean
  cli_ok: boolean
  pairs: number
  distinct: number
  truncated: number
}

export interface StudyData {
  implementation?: string
  node?: string
  platform?: string
  repeats: number
  seed: number
  controls: Record<string, ControlResult>
  timings: Record<string, Record<string, ArmSummary>>
}

export interface AuditRecord {
  delay: number
  key: string
  median_ms: number
  p95_ms: number
  n: number
  wins: number
  change: string
}

export function summarize(samples: readonly number[]): { median_ms: number; p95_ms: number } {
  const sorted = [...samples].sort((a, b) => a - b)
  const percentile = (p: number): number => sorted[Math.ceil(sorted.length * p) - 1]
  return { median_ms: percentile(.5), p95_ms: percentile(.95) }
}

export function audit(data: StudyData): AuditRecord[] {
  const records: AuditRecord[] = []
  for (const delay of [0, 80]) {
    const set = data.timings[delay]
    const base = set.one_bundle.samples_ms
    for (const key of arms) {
      const arm = set[key]
      const values = arm.samples_ms
      assert.equal(values.length, data.repeats)
      assert(values.every(n => Number.isFinite(n) && n > 0))
      assert.equal(arm.unique_pairs, 4)
      assert.equal(arm.accepted, data.repeats)
      const { median_ms, p95_ms } = summarize(values)
      assert.equal(arm.median_ms, median_ms)
      assert.equal(arm.p95_ms, p95_ms)
      records.push({ delay, key, median_ms, p95_ms, n: values.length,
        wins: values.filter((n, i) => n < base[i]).length,
        change: ((median_ms / set.one_bundle.median_ms - 1) * 100).toFixed(1) + '%' })
    }
  }
  for (const key of ['wrong', 'long']) {
    assert.equal(data.controls[key].accepted, false)
    assert.equal(data.controls[key].cli_ok, !(key === 'long' && data.implementation === 'public-node'))
  }
  return records
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  let count = 0
  const sources: (string | URL)[] = process.argv.slice(2)
  if (!sources.length) sources.push(...['samples','repeat'].map(key => new URL('../web/data/' + key + '.json', import.meta.url)))
  for (const source of sources) {
    const rows = audit(JSON.parse(readFileSync(source, 'utf8')))
    count += rows.reduce((n, r) => n + r.n, 0)
    console.table(rows)
  }
  console.log(count, 'measured batches. Wins compare each round with the bundle.')
}
