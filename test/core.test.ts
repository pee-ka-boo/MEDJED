import assert from 'node:assert/strict'
import { test } from 'node:test'
import { setTimeout as delay } from 'node:timers/promises'
import { demo, plan } from '../src/demo.ts'
import { run, type RowEvent, type Worker, type WorkerReply } from '../src/swarm.ts'

const task = (id: string, fields: Record<string, unknown> = {}) => ({ id, prompt: id, ...fields })

test('rejects invalid graphs and limits before making any calls', async () => {
  let calls = 0
  const worker = () => { calls++; return { text: 'ok' } }
  for (const tasks of [
    [], Array.from({ length: 33 }, (_, i) => task('item' + i)), [task('a'), task('a')],
    [task('a', { dependsOn: ['missing'] })],
    [task('a', { dependsOn: ['b'] }), task('b', { dependsOn: ['a'] })],
    [task('a'), task('b', { dependsOn: ['a','a'] })],
    [task('a', { prompt: ' ' })], [task('a', { prompt: 'a'.repeat(32769) })],
    [task('a', { expect: '' })], [task('a', { revision: 2 })], [task('a', { typo: 'unexpected' })],
    [task('a', { optional: true })], [task('a', { optional: 'yes' })],
    [task('a'), task('b', { optional: true, dependsOn: ['a'] }), task('c', { dependsOn: ['b'] })],
  ]) await assert.rejects(run(tasks, worker), TypeError)
  for (const limits of [{ concurrency: 9 }, { concurrency: 1.5 }, { maxCalls: 0 }, { timeout: -1 }]) {
    await assert.rejects(run([task('a')], worker, limits), TypeError)
  }
  assert.equal(calls, 0)
})

test('ready tasks fill the available slots and results keep input order', async () => {
  const tasks = [task('merge', { dependsOn: ['b','a'] }), task('a', { expect: 'A' }), task('b'), task('c')]
  const starts: string[] = [], finishes: string[] = [], events: RowEvent[] = []
  // Release A only after C starts. A scheduler that waits for a full wave cannot progress.
  const gate = Promise.withResolvers<void>()
  let active = 0, peak = 0
  const batch = await run(tasks, async (prompt, signal) => {
    const id = prompt.split('\n')[0]
    starts.push(id)
    peak = Math.max(peak, ++active)
    if (id === 'a') {
      signal.addEventListener('abort', () => gate.reject(signal.reason), { once: true })
      await gate.promise
    }
    if (id === 'c') gate.resolve()
    if (id === 'merge') {
      assert(finishes.includes('a') && finishes.includes('b'))
      assert.deepEqual(JSON.parse(prompt.split('\n').at(-1)!), [
        { id: 'b', text: 'B', verified: null }, { id: 'a', text: 'A', verified: true },
      ])
    }
    finishes.push(id)
    active--
    return { text: id.toUpperCase() }
  }, { concurrency: 2, timeout: 2000, onChange: row => events.push(row) })
  assert.equal(batch.ok, true)
  assert.equal(peak, 2)
  assert.equal(batch.usage.peak, peak)
  assert.deepEqual(starts, ['a','b','c','merge'])
  assert.equal(finishes[0], 'b')
  assert.deepEqual(batch.results.map(row => row.id), tasks.map(row => row.id))
  for (const { id } of tasks) {
    assert.deepEqual(events.filter(row => row.id === id).map(row => row.status), ['queued','running','completed'])
  }
})

test('same revision reuses in-flight answers and applies separate acceptance checks', async () => {
  const question = (id: string, revision: string, fields: Record<string, unknown> = {}) => task(id, { prompt: 'colour?', revision, ...fields })
  const batch = await run([
    question('original', 'v1', { expect: 'blue' }),
    question('duplicate', 'v1', { expect: 'red' }),
    question('new', 'v2'),
  ], async () => ({ text: ' blue ', usage: { input: 7, output: 2 } }), { concurrency: 1 })
  assert.equal(batch.ok, false)
  assert.equal(batch.complete, true)
  assert.deepEqual(batch.results.map(row => row.verified), [true, false, null])
  assert.equal(batch.results[1].reusedFrom, 'original')
  assert.equal(batch.results[2].reusedFrom, undefined)
  assert.equal(batch.usage.calls, 2)
  assert.equal(batch.usage.reused, 1)
  assert.equal(batch.usage.input, 14)
  assert.equal(batch.usage.output, 4)
  assert.equal(batch.usage.unknown, 0)

  const second = await run([
    task('answer', { prompt: 'compile', dependsOn: ['first'] }),
    task('later', { prompt: 'compile', dependsOn: ['first'] }),
    task('first'),
  ], async () => ({ text: 'fresh' }), { maxCalls: 2 })
  assert.equal(second.results[1].reusedFrom, 'answer')
  assert.equal(second.usage.calls, 2)
  assert.equal(second.usage.reused, 1)
})

test('identical questions with different evidence stay separate', async () => {
  const inputs = ['a', 'b']
  const tasks = inputs.map(id => task(id)).concat(inputs.map(id =>
    task('summary-' + id, { prompt: 'summarize', dependsOn: [id] })))
  const batch = await run(tasks, async prompt => ({ text: prompt }))
  assert.equal(batch.usage.calls, 4)
  assert.notEqual(batch.results[2].report, batch.results[3].report)
  assert.equal(batch.complete, true)
  assert.equal(batch.verified, false)
})

test('a blocked branch cannot consume calls or suppress independent results', async () => {
  const seen: string[] = []
  const batch = await run([
    task('bad', { expect: 'correct' }), task('downstream', { dependsOn: ['bad'] }),
    task('cut', { expect: 'correct' }), task('empty'), task('ok', { expect: 'correct' }),
  ], prompt => {
    seen.push(prompt)
    return { text: prompt === 'empty' ? ' ' : prompt === 'bad' ? 'wrong' : 'correct', truncated: prompt === 'cut' }
  })
  assert(!seen.includes('downstream'))
  assert.deepEqual(batch.results.map(row => row.status), ['failed','skipped','failed','failed','completed'])
  assert.deepEqual(batch.results.map(row => row.complete), [true,false,false,false,true])
  assert.equal(batch.results[2].verified, false)
  assert.equal(batch.results[4].verified, true)
  assert.equal(batch.usage.unknown, 4)
  assert.equal(batch.ok, false)
  assert.equal(batch.complete, false)
})

test('malformed or missing worker replies fail rows without rejecting the batch', async () => {
  const replies: Record<string, unknown> = {
    missing: null,
    absent: undefined,
    empty: {},
    array: [],
    text: { text: 7 },
    truncated: { text: 'ok', truncated: 'no' },
    good: { text: 'ok' },
  }
  const batch = await run(Object.keys(replies).map(id => task(id)),
    async prompt => replies[prompt] as WorkerReply, { concurrency: 2 })
  assert.equal(batch.ok, false)
  assert.equal(batch.complete, false)
  assert.equal(batch.usage.calls, 7)
  assert.equal(batch.usage.unknown, 7)
  assert.deepEqual(batch.results.map(row => row.status), [
    'failed', 'failed', 'failed', 'failed', 'failed', 'failed', 'completed',
  ])
  for (const row of batch.results.slice(0, -1)) {
    assert.equal(row.ok, false)
    assert.equal(row.complete, false)
    assert.equal(row.verified, false)
    assert.equal(row.error, 'Empty or malformed answer')
  }
  assert.equal(batch.results.at(-1)?.report, 'ok')
})

test('worker failures normalize error messages and retain reported usage', async () => {
  const batch = await run([task('text'), task('object'), task('error')], async prompt => {
    if (prompt === 'text') throw 'no detail'
    if (prompt === 'object') throw { message: 42, usage: { input: 3, output: 2 } }
    throw Object.assign(Error('provider failed'), { usage: { input: 4, output: 1 } })
  }, { concurrency: 1 })
  assert.deepEqual(batch.results.map(row => row.error), ['Worker failed', 'Worker failed', 'provider failed'])
  assert.equal(batch.usage.unknown, 1)
  assert.equal(batch.usage.unpriced, 2)
  assert.equal(batch.usage.input, 7)
  assert.equal(batch.usage.output, 3)
  assert.equal(batch.ok, false)
})

test('a failed call is charged once, partial counts stay unknown and reuse consumes no budget', async () => {
  const worker: Worker = async prompt => {
    if (prompt === 'failed') throw Object.assign(Error('Failed'), { usage: { input: 9, output: 3 } })
    return { text: 'done', usage: { input: 5 } }
  }
  const batch = await run([task('failed'), task('partial'), task('extra'), task('copy', { prompt: 'partial' })],
    worker, { maxCalls: 2 })
  assert.equal(batch.usage.calls, 2)
  assert.equal(batch.usage.reused, 1)
  assert.equal(batch.usage.unknown, 1)
  assert.equal(batch.usage.unpriced, 1)
  assert.equal(batch.usage.priced, 0)
  assert.equal(batch.usage.input, 9)
  assert.equal(batch.usage.output, 3)
  assert.equal(batch.results[2].status, 'skipped')
  assert.match(batch.results[2].error!, /budget/i)
  assert.equal(batch.results[3].ok, true)
})

test('cancellation before dispatch and in flight leaves no unreported rows', async () => {
  const tasks = [task('a'), task('b')]
  const controller = new AbortController()
  const worker: Worker = async (_, signal) => {
    controller.abort()
    signal.throwIfAborted()
    return { text: '' }
  }
  for (const calls of [1, 0]) {
    const batch = await run(tasks, worker, { signal: controller.signal, concurrency: 1 })
    assert.equal(batch.usage.calls, calls)
    assert.deepEqual(batch.results.map(row => row.status), ['cancelled','cancelled'])
    assert.equal(batch.complete, false)
  }
})

test('one deadline covers all running and queued work', async () => {
  const batch = await run([task('a'), task('b'), task('c')], async (_, signal) => {
    return await delay(2000, { text: 'too late' }, { signal })
  }, { concurrency: 2, timeout: 40 })
  assert.equal(batch.usage.calls, 2)
  assert(batch.results.every(row => row.status === 'cancelled' && /deadline/i.test(row.error!)))
})

test('a worker that ignores AbortSignal does not extend a pending deadline', async () => {
  const started = performance.now()
  const batch = await run([task('a'), task('b'), task('c')], () => new Promise<never>(() => {}), {
    concurrency: 2, timeout: 30,
  })
  assert(performance.now() - started < 1000)
  assert.equal(batch.usage.calls, 2)
  assert.equal(batch.usage.unknown, 2)
  assert(batch.results.every(row => row.status === 'cancelled' && /deadline/i.test(row.error!)))
})

test('optional branches never fail required acceptance and are cancelled when required work settles', async () => {
  const gate = Promise.withResolvers<void>()
  const optionalStarted = Promise.withResolvers<void>()
  const pending = run([
    task('required', { expect: 'ok' }),
    task('optional', { optional: true }),
  ], async (prompt) => {
    if (prompt === 'required') {
      await gate.promise
      return { text: 'ok' }
    }
    optionalStarted.resolve()
    return await new Promise<never>(() => {})
  }, { concurrency: 2, timeout: 2000 })
  await optionalStarted.promise
  gate.resolve()
  const batch = await pending
  assert.equal(batch.ok, true)
  assert.equal(batch.complete, true)
  assert.equal(batch.verified, true)
  assert.equal(batch.usage.calls, 2)
  assert.deepEqual(batch.results.map(row => [row.id, row.status, row.optional]), [
    ['required', 'completed', undefined],
    ['optional', 'cancelled', true],
  ])
  assert.match(batch.results[1].error!, /optional work cancelled/i)
})

test('an optional failure is reported without failing the required decision', async () => {
  const batch = await run([
    task('required', { expect: 'ok' }),
    task('optional', { optional: true, expect: 'approved' }),
  ], prompt => ({ text: prompt === 'required' ? 'ok' : 'rejected' }), { concurrency: 2 })
  assert.equal(batch.ok, true)
  assert.equal(batch.complete, true)
  assert.equal(batch.verified, true)
  assert.equal(batch.results[0].verified, true)
  assert.equal(batch.results[1].verified, false)
  assert.equal(batch.results[1].optional, true)
})

test('optional branches cannot consume calls reserved for unstarted required work', async () => {
  const batch = await run([
    task('after', { expect: 'A', dependsOn: ['start'] }),
    task('start', { expect: 'S' }),
    task('spare', { optional: true, expect: 'S' }),
  ], prompt => ({ text: prompt.toUpperCase().charAt(0) }), { concurrency: 2, maxCalls: 2 })
  assert.equal(batch.ok, true)
  assert.equal(batch.usage.calls, 2)
  assert.deepEqual(batch.results.map(row => [row.id, row.status]), [
    ['after', 'completed'], ['start', 'completed'], ['spare', 'skipped'],
  ])
  assert.equal(batch.results[2].optional, true)
  assert.match(batch.results[2].error!, /budget/i)
})

test('a failed required row cancels pending optional work without stalling the batch', { timeout: 2000 }, async () => {
  let calls = 0
  const batch = await run([
    task('required', { expect: 'ok' }),
    task('optional', { optional: true }),
  ], prompt => {
    calls++
    return { text: prompt === 'required' ? 'wrong' : 'ok' }
  }, { concurrency: 1, timeout: 500 })
  assert.equal(calls, 1)
  assert.equal(batch.ok, false)
  assert.deepEqual(batch.results.map(row => [row.id, row.status, row.optional]), [
    ['required', 'failed', undefined],
    ['optional', 'cancelled', true],
  ])
  assert.match(batch.results[1]!.error!, /optional work cancelled/i)
})

test('optional work does not start after the last required row is skipped', async () => {
  const calls: string[] = []
  const batch = await run([
    task('sum', { expect: '5' }),
    task('release', { dependsOn: ['sum'] }),
    task('compare', { optional: true }),
  ], prompt => {
    calls.push(prompt)
    return { text: prompt === 'sum' ? '4' : 'ok' }
  }, { concurrency: 1, timeout: 500 })
  assert.deepEqual(calls, ['sum'])
  assert.equal(batch.ok, false)
  assert.deepEqual(batch.results.map(row => [row.id, row.status]), [
    ['sum', 'failed'], ['release', 'skipped'], ['compare', 'cancelled'],
  ])
  assert.match(batch.results[2]!.error!, /optional work cancelled/i)
})

test('the local document example changes its plan without changing the verified facts', async () => {
  const direct = await demo({}, 0)
  const split = await demo({ concurrency: 3 }, 80)
  assert.equal(direct.plan.mode, 'bundle')
  assert.equal(direct.usage.calls, 1)
  assert.equal(split.plan.mode, 'parallel')
  assert.equal(split.usage.peak, 2)
  assert.equal(split.usage.calls, 4)
  assert(direct.verified && split.verified)
  assert.equal(split.results.map(row => row.report).join('\n'), direct.results[0].report)
  assert.equal(plan(4, 3, 5, 3, 4).mode, 'bundle')
  assert.equal(plan(4, 80, 5, 3, 1).width, 1)
})

test('overlapping batches in one process isolate cancellation, answers and usage', async () => {
  const tasks = [task('same')]
  const source = new AbortController()
  const gate = Promise.withResolvers<void>()
  const left = run(tasks, async () => {
    await gate.promise
    return { text: 'left', usage: { input: 13, output: 2 } }
  }, { signal: source.signal })
  const right = run(tasks, async () => {
    source.abort()
    gate.resolve()
    return { text: 'right', usage: { input: 7, output: 3 } }
  })
  const [a,b] = await Promise.all([left,right])
  assert.equal(a.results[0].status, 'cancelled')
  assert.equal(b.results[0].report, 'right')
  assert.equal(b.usage.input, 7)
  assert.equal(b.usage.output, 3)
  assert.equal(b.usage.reused, 0)
})
