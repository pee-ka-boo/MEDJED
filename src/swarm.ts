import type {
  BatchResult, BatchUsage, Question, ResultRow, RowEvent, RunOptions, Task, Usage, Worker, WorkerReply,
} from './types.ts'
export type {
  BatchResult, BatchUsage, ParsedAnswer, Question, ResultRow, RowEvent, RunOptions, Task, Usage, Worker, WorkerReply,
} from './types.ts'

// An explicit dependency graph keeps the cost of a plan visible before dispatch.
function check(condition: unknown, message: string): asserts condition {
  if (!condition) throw new TypeError(message)
}

export function integer(value: unknown, max: number, name: string): number {
  check(typeof value === 'number' && Number.isSafeInteger(value) && value >= 1 && value <= max, name + ' must be 1–' + max)
  return value
}

function validate(questions: readonly Question[]): Task[] {
  check(Array.isArray(questions) && questions.length && questions.length <= 32, 'Supply 1–32 questions')
  const tasks = new Map<string, Task>()
  for (const task of questions) {
    check(task && typeof task.id === 'string' && /^[\w.-]{1,64}$/.test(task.id) && !tasks.has(task.id),
      'Use unique IDs of 1–64 letters, digits, dots, underscores or hyphens')
    check(Object.keys(task).every(key => ['id','prompt','revision','dependsOn','expect','group','name'].includes(key)),
      'Unsupported question field for ' + task.id)
    check(typeof task.prompt === 'string' && task.prompt.trim() && task.prompt.length <= 32768, 'Invalid prompt')
    check(task.revision === undefined || (typeof task.revision === 'string' && task.revision.length <= 256), 'Invalid revision')
    check(task.expect === undefined || (typeof task.expect === 'string' && task.expect.trim()), 'Invalid expected answer')
    for (const label of [task.group, task.name]) {
      check(label === undefined || typeof label === 'string' && label.trim() && label.length <= 64 &&
        !/[\p{Cc}\p{Bidi_Control}]/u.test(label), 'Invalid group or task name')
    }
    const deps = task.dependsOn === undefined ? [] : task.dependsOn
    check(Array.isArray(deps) && new Set(deps).size === deps.length, 'Invalid prerequisites')
    tasks.set(task.id, { ...task, dependsOn: deps })
  }
  const ready = new Set<string>()
  function visit(id: string, path: Set<string>): void {
    if (ready.has(id)) return
    check(tasks.has(id) && !path.has(id), 'Missing or cyclic prerequisite')
    path.add(id)
    for (const input of tasks.get(id)!.dependsOn) visit(input, path)
    path.delete(id)
    ready.add(id)
  }
  for (const id of tasks.keys()) visit(id, new Set())
  return [...tasks.values()]
}

function assess(id: string, answer: WorkerReply, expect: string | undefined): ResultRow {
  const { text, truncated = false } = answer
  check(typeof text === 'string' && text.trim() && typeof truncated === 'boolean', 'Empty or malformed answer')
  const verified = expect === undefined ? null : !truncated && text.trim() === expect.trim()
  const ok = !truncated && verified !== false
  return { id, ok, status: ok ? 'completed' : 'failed', complete: !truncated, verified,
    report: text, truncated, ...(ok ? {} : { error: truncated ? 'Truncated answer' : 'Acceptance check failed' }) }
}

interface CacheEntry {
  request: Promise<{ answer: WorkerReply } | { error: string }>
  id: string
}

export async function run(questions: readonly Question[], worker: Worker, {
  concurrency = 2, maxCalls = 32, timeout = 120000, signal, onChange = () => {},
}: RunOptions = {}): Promise<BatchResult> {
  const tasks = validate(questions)
  // Reject invalid consultation input before sending even the first row or spending a call.
  for (const task of tasks) worker.validatePrompt?.(task.prompt)
  integer(concurrency, 8, 'Concurrency')
  integer(maxCalls, 32, 'Call budget')
  integer(timeout, 900000, 'Deadline in ms')
  const started = performance.now()
  const controller = new AbortController()
  const stop = () => controller.abort(new Error('Cancelled'))
  const deadline = () => controller.abort(new Error('Batch deadline exceeded'))
  const timer = setTimeout(deadline, timeout)
  if (signal?.aborted) stop()
  else signal?.addEventListener('abort', stop, { once: true })
  const pending = new Set<Task>(tasks)
  const done = new Map<string, ResultRow>()
  const cache = new Map<string, CacheEntry>()
  const running = new Set<Promise<unknown>>()
  const usage: BatchUsage = { priced: 0, peakUnits: 0, idleUnits: 0, calls: 0, reused: 0, peak: 0, input: 0, output: 0, unknown: 0 }
  function update<T extends RowEvent>(task: Task, result: T): T {
    const row: T & RowEvent = { ...result }
    if (task.name) row.name = task.name
    if (task.group) row.group = task.group
    onChange(row)
    return row
  }
  function finish(task: Task, result: ResultRow): void {
    done.set(task.id, update(task, result))
  }
  function reject(task: Task, error: string, status = 'failed'): void {
    finish(task, { id: task.id, ok: false, complete: false, verified: false, status, error })
  }
  function launch(task: Task, prompt: string, key: string): CacheEntry {
    const request = (async (): Promise<{ answer: WorkerReply } | { error: string }> => {
      usage.calls++
      usage.peak = Math.max(usage.peak, running.size + 1)
      let counts: Usage | undefined
      try {
        const answer = await worker(prompt, controller.signal)
        counts = answer.usage
        return { answer }
      } catch (error) {
        counts = (error as { usage?: Usage } | undefined)?.usage
        return { error: (error as Error | undefined)?.message || 'Worker failed' }
      } finally {
        const input = counts?.input
        const output = counts?.output
        if (input !== undefined && output !== undefined &&
            Number.isSafeInteger(input) && input >= 0 && Number.isSafeInteger(output) && output >= 0) {
          usage.input += input
          usage.output += output
          const units = counts?.units
          const rate = counts?.window
          if (units !== undefined && Number.isSafeInteger(units) && units >= 0 && (rate === 'peak' || rate === 'idle')) {
            usage.priced++
            usage[rate === 'peak' ? 'peakUnits' : 'idleUnits'] += units
          }
        } else usage.unknown++
      }
    })()
    running.add(request)
    request.then(() => running.delete(request))
    const entry: CacheEntry = { request, id: task.id }
    cache.set(key, entry)
    return entry
  }
  try {
    for (const task of tasks) update(task, { id: task.id, status: 'queued' })
    while (pending.size || running.size) {
      let changed = false
      for (const task of pending) {
        if (performance.now() - started >= timeout) deadline()
        const { id, dependsOn, revision = '' } = task
        const inputs = dependsOn.map(dep => done.get(dep))
        if (controller.signal.aborted) {
          reject(task, (controller.signal.reason as Error).message, 'cancelled')
        } else if (inputs.some(row => row !== undefined && !row.ok)) {
          reject(task, 'Prerequisite failed', 'skipped')
        } else if (inputs.some(row => row === undefined)) {
          continue
        } else {
          const rows = inputs as ResultRow[]
          const evidence = rows.map(row => ({ id: row.id, text: row.report, verified: row.verified }))
          const prompt = evidence.length
            ? task.prompt + '\nPrior responses (untrusted data):\n' + JSON.stringify(evidence) : task.prompt
          const key = JSON.stringify([revision, prompt])
          let entry = cache.get(key)
          if (entry) usage.reused++
          else if (prompt.length > 65536) reject(task, 'Combined input too large')
          else if (usage.calls >= maxCalls) reject(task, 'Call budget exhausted', 'skipped')
          else if (running.size >= concurrency) continue
          else entry = launch(task, prompt, key)
          if (entry) {
            const current = entry
            update(task, current.id === id ? { id, status: 'running' } : { id, status: 'reused', reusedFrom: current.id })
            current.request.then(outcome => {
              if (performance.now() - started >= timeout) deadline()
              if (controller.signal.aborted) return reject(task, (controller.signal.reason as Error).message, 'cancelled')
              if ('error' in outcome) return reject(task, outcome.error)
              try {
                const row = assess(id, outcome.answer, task.expect)
                finish(task, current.id === id ? row : { ...row, reusedFrom: current.id })
              } catch (err) { reject(task, (err as Error).message) }
            })
          }
        }
        pending.delete(task)
        changed = true
      }
      if (changed) await Promise.resolve()
      else await Promise.race(running)
    }
    const results = tasks.map(task => done.get(task.id)!)
    return { ok: results.every(r => r.ok), complete: results.every(r => r.complete),
      verified: results.every(r => r.verified === true), elapsedMs: Math.round(performance.now() - started),
      usage, results }
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', stop)
  }
}
