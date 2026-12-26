import { setTimeout as delay } from 'node:timers/promises'
import { run, integer } from './swarm.mjs'

const docs = ['A|blue|v1', 'B|red|v2', 'C|green|v3', 'D|yellow|v4']
const gold = ['A = blue', 'B = red', 'C = green', 'D = yellow']

// Choose the smallest width that minimizes estimated time on equal, independent inputs.
export function plan(count, waitMs, setupMs, dispatchMs, ceiling) {
  let best = { mode: 'bundle', width: 1, estimateMs: setupMs + count * waitMs }
  for (let width = 2; width <= Math.min(count, ceiling); width++) {
    const estimateMs = setupMs + (count - 1) * dispatchMs + Math.ceil(count / width) * waitMs
    if (estimateMs < best.estimateMs) best = { mode: 'parallel', width, estimateMs }
  }
  return best
}

export async function demo(options = {}, waitMs = 80) {
  integer(options.concurrency ?? 4, 8, 'Concurrency')
  const choice = plan(docs.length, waitMs, 5, 3, options.maxCalls < docs.length ? 1 : options.concurrency ?? 4)
  const tasks = choice.mode === 'bundle'
    ? [{ id: 'bundle', prompt: docs.join('\n'), expect: gold.join('\n') }]
    : docs.map((prompt, i) => ({ id: prompt[0], prompt, expect: gold[i] }))
  const batch = await run(tasks, async (prompt, signal) => {
    const lines = []
    for (const record of prompt.split('\n')) {
      const [id, value] = record.split('|')
      if (waitMs) await delay(waitMs, undefined, { signal })
      lines.push(id + ' = ' + value)
    }
    return { text: lines.join('\n'), usage: { input: 0, output: 0 } }
  }, { ...options, concurrency: choice.width })
  return { ...batch, plan: choice }
}
