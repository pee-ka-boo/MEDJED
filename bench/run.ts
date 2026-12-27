// Compare CLI cold starts. The child PATH contains only our synthetic reader.
import { spawnSync } from 'node:child_process'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import assert from 'node:assert/strict'
import { arms, summarize, audit, type StudyData } from './summary.ts'
import type { BatchResult } from '../src/types.ts'

const docs = ['A|blue|v1', 'B|red|v2', 'C|green|v3', 'D|yellow|v4']
const gold = ['A=blue','B=red','C=green','D=yellow']
const cli = fileURLToPath(new URL('../src/cli.ts', import.meta.url))
const cases = arms.map((key, i) => ({ key, width: [1,1,2,4,4][i],
  groups: i === 0 ? [docs] : (i === 4 ? [...docs,...docs] : docs).map(doc => [doc]) }))
const fixture = String.raw`
import { readFileSync } from "node:fs"
import { setTimeout as delay } from "node:timers/promises"
const request = readFileSync(0, "utf8")
if (!request.startsWith("Answer in English only.")) throw Error("Missing consultation policy")
const { docs, wait, fault } = JSON.parse(JSON.parse(request.split("\n").at(-1)))
const pairs = {}
for (const doc of docs) {
  if (wait) await delay(wait)
  const [name, value] = doc.split("|")
  pairs[name] = value
}
if (fault === "wrong") pairs.A = "purple"
const text = JSON.stringify(pairs) + (fault === "long" ? "x".repeat(12500) : "")
console.log(JSON.stringify({type:"item.completed", item:{type:"agent_message", phase:"final_answer", text}}))
console.log(JSON.stringify({type:"turn.completed"}))
`
const root = mkdtempSync(join(tmpdir(), 'medjed-bench-'))

function batch({ groups, width }: { groups: string[][]; width: number }, wait: number, fault = '') {
  // Separate revisions deliberately force redundant calls in the repeat arm only.
  const questions = groups.map((docs, i) => ({
    id: 'q' + i, revision: i < 4 ? 'first' : 'second',
    prompt: JSON.stringify({ docs, wait, fault: i === 0 ? fault : '' }),
  }))
  const start = performance.now()
  const child = spawnSync(process.execPath, [cli, 'delegate', 'consult', '--concurrency', String(width)], {
    cwd: root, input: JSON.stringify({ questions }), encoding: 'utf8', timeout: 15000,
    env: { HOME: root, TMPDIR: root, PATH: root },
  })
  assert.equal(child.status, fault === 'long' ? 1 : 0, child.stderr)
  const reply = JSON.parse(child.stdout) as BatchResult & { provider?: string }
  assert.deepEqual(reply.results.map(r => r.id), questions.map(q => q.id))
  assert.equal(reply.usage.calls, questions.length)
  const pairs: string[] = []
  let truncated = 0
  for (const row of reply.results) {
    if (row.truncated) { truncated++; continue }
    assert(row.ok)
    for (const [id, value] of Object.entries(JSON.parse(row.report!) as Record<string, unknown>)) pairs.push(id + '=' + (value as string))
  }
  const unique = [...new Set(pairs)].sort()
  const accepted = !truncated && JSON.stringify(unique) === JSON.stringify(gold)
  return { ms: Number((performance.now() - start).toFixed(2)), accepted, cli_ok: reply.ok,
    pairs: pairs.length, distinct: unique.length, truncated }
}

function collect(): StudyData {
  const repeats = process.argv.includes('--quick') ? 1 : 21
  const data: StudyData = { implementation: 'public-node', node: process.version, platform: process.platform,
    repeats, seed: 426, controls: {}, timings: { 0: {}, 80: {} } }
  for (const fault of ['wrong','long']) data.controls[fault] = batch(cases[2], 0, fault)
  let state = data.seed
  const jobs = [0,80].flatMap(wait => cases.map(arm => ({ arm, wait, samples: [] as number[] })))
  for (let round = 0; round <= repeats; round++) {
    for (let i = jobs.length - 1; i > 0; i--) {
      state = (Math.imul(state, 1664525) + 1013904223) >>> 0
      const j = Math.floor(state / 2 ** 32 * (i + 1))
      ;[jobs[i], jobs[j]] = [jobs[j], jobs[i]]
    }
    for (const { arm, wait, samples } of jobs) {
      const row = batch(arm, wait)
      assert(row.accepted && row.distinct === 4)
      if (round) samples.push(row.ms)
    }
  }
  for (const { arm, wait, samples } of jobs) {
    data.timings[wait][arm.key] = {
      calls: arm.groups.length, width: arm.width, pairs: arm.groups.flat().length, unique_pairs: 4,
      accepted: repeats, samples_ms: samples, ...summarize(samples),
    }
  }
  audit(data)
  return data
}

try {
  writeFileSync(join(root, 'codex'), '#!' + process.execPath + '\n' + fixture, { mode: 0o700 })
  console.log(JSON.stringify(collect(), null, 2))
} finally {
  rmSync(root, { recursive: true, force: true })
}
