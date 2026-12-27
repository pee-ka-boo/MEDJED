import { setTimeout as delay } from 'node:timers/promises'
import { run, integer } from './swarm.ts'
import type { BatchResult, RunOptions } from './types.ts'

const docs = ['A|blue|v1', 'B|red|v2', 'C|green|v3', 'D|yellow|v4']
const gold = ['A = blue', 'B = red', 'C = green', 'D = yellow']

export interface DemoPlan {
  mode: 'bundle' | 'parallel'
  width: number
  estimateMs: number
}

export type DemoOptions = RunOptions

export interface DemoResult extends BatchResult {
  plan: DemoPlan
}

// Choose the smallest width that minimizes estimated time on equal, independent inputs.
export function plan(count: number, waitMs: number, setupMs: number, dispatchMs: number, ceiling: number): DemoPlan {
  let best: DemoPlan = { mode: 'bundle', width: 1, estimateMs: setupMs + count * waitMs }
  for (let width = 2; width <= Math.min(count, ceiling); width++) {
    const estimateMs = setupMs + (count - 1) * dispatchMs + Math.ceil(count / width) * waitMs
    if (estimateMs < best.estimateMs) best = { mode: 'parallel', width, estimateMs }
  }
  return best
}

export async function demo(options: DemoOptions = {}, waitMs = 80): Promise<DemoResult> {
  integer(options.concurrency ?? 4, 8, 'Concurrency')
  const budget = options.maxCalls !== undefined && options.maxCalls < docs.length ? 1 : options.concurrency ?? 4
  const choice = plan(docs.length, waitMs, 5, 3, budget)
  const tasks = choice.mode === 'bundle'
    ? [{ id: 'bundle', prompt: docs.join('\n'), expect: gold.join('\n') }]
    : docs.map((prompt, i) => ({ id: prompt[0], prompt, expect: gold[i] }))
  const batch = await run(tasks, async (prompt, signal) => {
    const lines: string[] = []
    for (const record of prompt.split('\n')) {
      const [id, value] = record.split('|')
      if (waitMs) await delay(waitMs, undefined, { signal })
      lines.push(id + ' = ' + value)
    }
    return { text: lines.join('\n'), usage: { input: 0, output: 0 } }
  }, { ...options, concurrency: choice.width })
  return { ...batch, plan: choice }
}
