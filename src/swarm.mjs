// An explicit dependency graph keeps the cost of a plan visible before dispatch.
function check(condition, message) {
  if (!condition) throw new TypeError(message)
}

export function integer(value, max, name) {
  check(Number.isSafeInteger(value) && value >= 1 && value <= max, name + ' must be 1–' + max)
  return value
}

function validate(questions) {
  check(Array.isArray(questions) && questions.length && questions.length <= 32, 'Supply 1–32 questions')
  const tasks = new Map()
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
  const ready = new Set()
  function visit(id, path) {
    if (ready.has(id)) return
    check(tasks.has(id) && !path.has(id), 'Missing or cyclic prerequisite')
    path.add(id)
    for (const input of tasks.get(id).dependsOn) visit(input, path)
    path.delete(id)
    ready.add(id)
  }
  for (const id of tasks.keys()) visit(id, new Set())
  return [...tasks.values()]
}

function assess(id, answer, expect) {
  const { text, truncated = false } = answer
  check(typeof text === 'string' && text.trim() && typeof truncated === 'boolean', 'Empty or malformed answer')
  const verified = expect === undefined ? null : !truncated && text.trim() === expect.trim()
  const ok = !truncated && verified !== false
  return { id, ok, status: ok ? 'completed' : 'failed', complete: !truncated, verified,
    report: text, truncated, ...(ok ? {} : { error: truncated ? 'Truncated answer' : 'Acceptance check failed' }) }
}

/**
 * @typedef {{input: number, output: number, units?: number, window?: 'peak'|'idle'}} Usage
 * @typedef {{text: string, truncated?: boolean, usage?: Usage}} Reply
 * @typedef {((prompt: string, signal: AbortSignal) => Reply | Promise<Reply>) & {validatePrompt?: (prompt: string) => void}} Worker
 * @param {Array<{id: string, prompt: string, revision?: string, dependsOn?: string[], expect?: string, group?: string, name?: string}>} questions
 * @param {Worker} worker
 * @param {{concurrency?: number, maxCalls?: number, timeout?: number, signal?: AbortSignal,
 *   onChange?: (row: {id: string, status: string, name?: string, group?: string, error?: string, reusedFrom?: string}) => void}} [options]
 */
export async function run(questions, worker, {
  concurrency = 2, maxCalls = 32, timeout = 120000, signal, onChange = () => {},
} = {}) {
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
  const pending = new Set(tasks)
  const done = new Map()
  const cache = new Map()
  const running = new Set()
  const usage = { priced: 0, peakUnits: 0, idleUnits: 0, calls: 0, reused: 0, peak: 0, input: 0, output: 0, unknown: 0 }
  function update(task, result) {
    const row = { ...result }
    if (task.name) row.name = task.name
    if (task.group) row.group = task.group
    onChange(row)
    return row
  }
  function finish(task, result) {
    done.set(task.id, update(task, result))
  }
  function reject(task, error, status = 'failed') {
    finish(task, { id: task.id, ok: false, complete: false, verified: false, status, error })
  }
  function launch(task, prompt, key) {
    const request = (async () => {
      usage.calls++
      usage.peak = Math.max(usage.peak, running.size + 1)
      let counts
      try {
        const answer = await worker(prompt, controller.signal)
        counts = answer.usage
        return { answer }
      } catch (error) {
        counts = error?.usage
        return { error: error?.message || 'Worker failed' }
      } finally {
        if ([counts?.input, counts?.output].every(n => Number.isSafeInteger(n) && n >= 0)) {
          usage.input += counts.input
          usage.output += counts.output
          if (Number.isSafeInteger(counts.units) && counts.units >= 0 && ['peak','idle'].includes(counts.window)) {
            usage.priced++
            usage[counts.window + 'Units'] += counts.units
          }
        } else usage.unknown++
      }
    })()
    running.add(request)
    request.then(() => running.delete(request))
    const entry = { request, id: task.id }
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
          reject(task, controller.signal.reason.message, 'cancelled')
        } else if (inputs.some(row => row && !row.ok)) {
          reject(task, 'Prerequisite failed', 'skipped')
        } else if (!inputs.every(Boolean)) continue
        else {
          const evidence = inputs.map(row => ({ id: row.id, text: row.report, verified: row.verified }))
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
            update(task, entry.id === id ? { id, status: 'running' } : { id, status: 'reused', reusedFrom: entry.id })
            entry.request.then(({ answer, error }) => {
              if (performance.now() - started >= timeout) deadline()
              if (controller.signal.aborted) return reject(task, controller.signal.reason.message, 'cancelled')
              if (error) return reject(task, error)
              try {
                const row = assess(id, answer, task.expect)
                finish(task, entry.id === id ? row : { ...row, reusedFrom:entry.id })
              } catch (err) { reject(task, err.message) }
            })
          }
        }
        pending.delete(task)
        changed = true
      }
      if (changed) await Promise.resolve()
      else await Promise.race(running)
    }
    const results = tasks.map(task => done.get(task.id))
    return { ok: results.every(r => r.ok), complete: results.every(r => r.complete),
      verified: results.every(r => r.verified === true), elapsedMs: Math.round(performance.now() - started),
      usage, results }
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', stop)
  }
}
