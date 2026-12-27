import type {
  BatchResult, BatchUsage, Question, ResultRow, RowEvent, RunOptions, Task, Usage, Worker, WorkerReply,
} from './types.ts'
export type {
  BatchResult, BatchUsage, ParsedAnswer, Question, ResultRow, RowEvent, RunOptions, Task, Usage, Worker, WorkerReply,
} from './types.ts'

type Outcome = { answer: unknown } | { error: string; cancelled?: boolean }

// An explicit dependency graph keeps the cost of a plan visible before dispatch.
function check(condition: unknown, message: string): asserts condition {
  if (!condition) throw new TypeError(message)
}

function errorMessage(value: unknown, fallback: string): string {
  if (!value || typeof value !== 'object') return fallback
  const text = (value as { message?: unknown }).message
  return typeof text === 'string' && text.length ? text : fallback
}

function usageOf(value: unknown): Usage | undefined {
  if (!value || typeof value !== 'object') return undefined
  try {
    const usage = (value as { usage?: unknown }).usage
    return usage && typeof usage === 'object' ? usage as Usage : undefined
  } catch {
    return undefined
  }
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
    check(Object.keys(task).every(key => ['id','prompt','revision','dependsOn','expect','group','name','optional'].includes(key)),
      'Unsupported question field for ' + task.id)
    check(typeof task.prompt === 'string' && task.prompt.trim() && task.prompt.length <= 32768, 'Invalid prompt')
    check(task.revision === undefined || (typeof task.revision === 'string' && task.revision.length <= 256), 'Invalid revision')
    check(task.expect === undefined || (typeof task.expect === 'string' && task.expect.trim()), 'Invalid expected answer')
    check(task.optional === undefined || typeof task.optional === 'boolean', 'Invalid optional flag')
    for (const label of [task.group, task.name]) {
      check(label === undefined || typeof label === 'string' && label.trim() && label.length <= 64 &&
        !/[\p{Cc}\p{Bidi_Control}]/u.test(label), 'Invalid group or task name')
    }
    const deps = task.dependsOn === undefined ? [] : task.dependsOn
    check(Array.isArray(deps) && new Set(deps).size === deps.length, 'Invalid prerequisites')
    tasks.set(task.id, { ...task, dependsOn: deps })
  }
  check([...tasks.values()].some(task => !task.optional), 'Supply at least one required question')
  for (const task of tasks.values()) {
    if (task.optional) continue
    for (const input of task.dependsOn) {
      check(tasks.get(input)?.optional !== true, 'Required question ' + task.id + ' cannot depend on optional prerequisite ' + input)
    }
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

function assess(id: string, answer: unknown, expect: string | undefined): ResultRow {
  check(answer && typeof answer === 'object' && !Array.isArray(answer), 'Empty or malformed answer')
  const { text, truncated = false } = answer as WorkerReply
  check(typeof text === 'string' && text.trim() && typeof truncated === 'boolean', 'Empty or malformed answer')
  const verified = expect === undefined ? null : !truncated && text.trim() === expect.trim()
  const ok = !truncated && verified !== false
  return { id, ok, status: ok ? 'completed' : 'failed', complete: !truncated, verified,
    report: text, truncated, ...(ok ? {} : { error: truncated ? 'Truncated answer' : 'Acceptance check failed' }) }
}

interface CacheEntry {
  request: Promise<Outcome>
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
  const batch = new AbortController()
  let notifyStop!: () => void
  const stopPromise = new Promise<'stopped'>(resolve => { notifyStop = () => resolve('stopped') })
  let stopNotified = false
  const signalStop = (): void => {
    if (stopNotified) return
    stopNotified = true
    notifyStop()
  }
  const stop = (): void => {
    if (!batch.signal.aborted) batch.abort(new Error('Cancelled'))
    signalStop()
  }
  const deadline = (): void => {
    if (!batch.signal.aborted) batch.abort(new Error('Batch deadline exceeded'))
    signalStop()
  }
  const timer = setTimeout(deadline, timeout)
  if (signal?.aborted) stop()
  else signal?.addEventListener('abort', stop, { once: true })
  const requiredIds = new Set(tasks.filter(task => !task.optional).map(task => task.id))
  // Required work is admitted before optional branches; plan order is preserved inside each group.
  const pending = new Set<Task>([...tasks.filter(task => !task.optional), ...tasks.filter(task => task.optional)])
  const done = new Map<string, ResultRow>()
  const cache = new Map<string, CacheEntry>()
  const running = new Set<Promise<Outcome>>()
  const inFlight = new Set<string>()
  const optionalControllers = new Set<AbortController>()
  let optionalCut = false
  const usage: BatchUsage = {
    priced: 0, unpriced: 0, peakUnits: 0, idleUnits: 0, calls: 0, reused: 0,
    peak: 0, input: 0, output: 0, unknown: 0,
  }
  const requiredUnstarted = (): number => {
    let count = 0
    for (const id of requiredIds) if (!done.has(id) && !inFlight.has(id)) count++
    return count
  }
  const allRequiredSettled = (): boolean => [...requiredIds].every(id => done.has(id))
  const optionalCancelReason = 'Optional work cancelled after required tasks settled'
  function update<T extends RowEvent>(task: Task, result: T): T {
    const row: T & RowEvent = { ...result }
    if (task.name) row.name = task.name
    if (task.group) row.group = task.group
    if (task.optional) row.optional = true
    onChange(row)
    return row
  }
  function finish(task: Task, result: ResultRow): void {
    done.set(task.id, update(task, result))
  }
  function reject(task: Task, error: string, status = 'failed'): void {
    finish(task, { id: task.id, ok: false, complete: false, verified: false, status, error })
  }
  function cutOptional(): void {
    if (optionalCut) return
    optionalCut = true
    for (const task of [...pending]) {
      if (!task.optional) continue
      reject(task, optionalCancelReason, 'cancelled')
      pending.delete(task)
    }
    for (const controller of [...optionalControllers]) {
      if (!controller.signal.aborted) controller.abort(new Error(optionalCancelReason))
    }
  }
  function launch(task: Task, prompt: string, key: string): CacheEntry {
    const call = new AbortController()
    let notifyCallStop!: () => void
    const callStopped = new Promise<'stopped'>(resolve => { notifyCallStop = () => resolve('stopped') })
    let callStopNotified = false
    const signalCallStop = (): void => {
      if (callStopNotified) return
      callStopNotified = true
      notifyCallStop()
    }
    const abortCall = (reason: unknown): void => {
      if (!call.signal.aborted) call.abort(reason)
      signalCallStop()
    }
    call.signal.addEventListener('abort', signalCallStop, { once: true })
    const onBatchAbort = (): void => abortCall(batch.signal.reason)
    if (batch.signal.aborted) onBatchAbort()
    else batch.signal.addEventListener('abort', onBatchAbort, { once: true })
    if (task.optional) optionalControllers.add(call)
    inFlight.add(task.id)
    const request = (async (): Promise<Outcome> => {
      usage.calls++
      usage.peak = Math.max(usage.peak, running.size + 1)
      let counts: Usage | undefined
      let outcome: Outcome = { error: 'Worker failed' }
      try {
        // A worker that ignores AbortSignal does not keep the scheduler waiting
        // past the deadline; a synchronously blocked event loop can still delay it.
        const invocation = Promise.resolve().then(() => worker(prompt, call.signal))
        const result = invocation.then(
          answer => ({ kind: 'answer' as const, answer }),
          (error: unknown) => ({ kind: 'error' as const, error }),
        )
        const raced = await Promise.race([
          result,
          callStopped.then(() => ({ kind: 'stopped' as const })),
          stopPromise.then(() => ({ kind: 'stopped' as const })),
        ])
        if (raced.kind === 'stopped') {
          const reason = call.signal.aborted ? call.signal.reason : batch.signal.reason
          outcome = { error: errorMessage(reason, 'Cancelled'), cancelled: true }
        } else if (raced.kind === 'answer') {
          counts = usageOf(raced.answer)
          outcome = { answer: raced.answer }
        } else {
          counts = usageOf(raced.error)
          outcome = { error: errorMessage(raced.error, 'Worker failed') }
        }
      } catch (error) {
        outcome = { error: errorMessage(error, 'Worker failed') }
      } finally {
        // Late fulfillment/rejection is already observed by `result`; it never
        // reopens this outcome or mutates the finalized batch decision.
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
          } else usage.unpriced++
        } else usage.unknown++
        batch.signal.removeEventListener('abort', onBatchAbort)
        optionalControllers.delete(call)
        inFlight.delete(task.id)
      }
      return outcome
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
      if (!optionalCut && allRequiredSettled()) cutOptional()
      let changed = false
      for (const task of pending) {
        if (performance.now() - started >= timeout) deadline()
        const { id, dependsOn, revision = '' } = task
        const inputs = dependsOn.map(dep => done.get(dep))
        if (batch.signal.aborted) {
          reject(task, errorMessage(batch.signal.reason, 'Cancelled'), 'cancelled')
        } else if (optionalCut && task.optional) {
          reject(task, 'Optional work cancelled after required tasks settled', 'cancelled')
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
          else if (task.optional && usage.calls + requiredUnstarted() >= maxCalls) continue
          else entry = launch(task, prompt, key)
          if (entry) {
            const current = entry
            update(task, current.id === id ? { id, status: 'running' } : { id, status: 'reused', reusedFrom: current.id })
            current.request.then(outcome => {
              if (performance.now() - started >= timeout) deadline()
              if (batch.signal.aborted) return reject(task, errorMessage(batch.signal.reason, 'Cancelled'), 'cancelled')
              if ('error' in outcome) return reject(task, outcome.error, outcome.cancelled ? 'cancelled' : 'failed')
              try {
                const row = assess(id, outcome.answer, task.expect)
                finish(task, current.id === id ? row : { ...row, reusedFrom: current.id })
              } catch (err) { reject(task, errorMessage(err, 'Failed')) }
            })
          }
        }
        pending.delete(task)
        changed = true
        // The last required row can settle synchronously inside this pass
        // (e.g. skipped after a failed prerequisite). Cut optional work before
        // the loop can admit it in the same pass.
        if (!task.optional && !optionalCut && allRequiredSettled()) cutOptional()
      }
      if (changed) await Promise.resolve()
      else if (running.size > 0) await Promise.race(running)
      else if (pending.size === 0) break
      else throw new Error('Scheduler stalled with pending work')
    }
    const results = tasks.map(task => done.get(task.id)!)
    const required = results.filter(row => !row.optional)
    return { ok: required.every(r => r.ok), complete: required.every(r => r.complete),
      verified: required.every(r => r.verified === true), elapsedMs: Math.round(performance.now() - started),
      usage, results }
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', stop)
  }
}
