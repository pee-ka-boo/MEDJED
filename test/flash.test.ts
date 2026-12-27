import assert from 'node:assert/strict'
import { test, type TestContext } from 'node:test'
import { flash } from '../src/flash.ts'

const json = (body: unknown): Response => new Response(JSON.stringify(body), {
  status: 200, headers: { 'content-type': 'application/json' },
})
const reply = (content: string, finish_reason = 'stop') => ({
  choices: [{ message: { content }, finish_reason }],
  usage: { prompt_tokens: 10, completion_tokens: 2 },
})

function setup(t: TestContext, responder: () => Response | Promise<Response>) {
  const previousKey = process.env.DEEPSEEK_API_KEY
  const previousFetch = globalThis.fetch
  let captured: { url: string; init: RequestInit | undefined } | undefined
  const mock: typeof fetch = async (input, init) => {
    captured = { url: String(input), init }
    return await responder()
  }
  process.env.DEEPSEEK_API_KEY = 'test-key'
  globalThis.fetch = mock
  t.after(() => {
    globalThis.fetch = previousFetch
    if (previousKey === undefined) delete process.env.DEEPSEEK_API_KEY
    else process.env.DEEPSEEK_API_KEY = previousKey
  })
  return () => captured
}

test('Flash sends one bounded request and parses the reply', async t => {
  const seen = setup(t, () => json(reply('blue')))
  const controller = new AbortController()
  const result = await flash('hello', controller.signal)
  const captured = seen()
  assert.equal(captured?.url, 'https://api.deepseek.com/chat/completions')
  assert.equal(captured?.init?.method, 'POST')
  assert.equal(captured?.init?.redirect, 'error')
  assert.equal(captured?.init?.signal, controller.signal)
  assert.equal(new Headers(captured?.init?.headers ?? {}).get('authorization'), 'Bearer test-key')
  assert.deepEqual(JSON.parse(String(captured?.init?.body)), {
    model: 'deepseek-flash', messages: [{ role: 'user', content: 'hello' }], stream: false, max_tokens: 4096,
  })
  assert.deepEqual(result, { text: 'blue', truncated: false, usage: { input: 10, output: 2 } })
})

test('Flash fails closed on oversized, malformed and failed responses', async t => {
  let mode = ''
  const seen = setup(t, () => {
    switch (mode) {
      case 'oversize': return new Response(new Uint8Array(2_000_001), { status: 200 })
      case 'declared': return new Response(new Uint8Array(10), {
        status: 200, headers: { 'content-length': '2000001' },
      })
      case 'malformed': return new Response('{not json', { status: 200 })
      case 'http': return new Response('busy', { status: 503 })
      case 'empty': return json({
        choices: [{ message: { content: ' ' }, finish_reason: 'stop' }],
        usage: { prompt_tokens: 4, completion_tokens: 2 },
      })
      case 'truncated': return json(reply('x'.repeat(12001), 'length'))
      default: throw Error('unexpected response mode')
    }
  })
  const signal = new AbortController().signal
  mode = 'oversize'
  await assert.rejects(flash('q', signal), /exceeds 2 MB/)
  mode = 'declared'
  await assert.rejects(flash('q', signal), /exceeds 2 MB/)
  mode = 'malformed'
  await assert.rejects(flash('q', signal), /invalid response/i)
  mode = 'http'
  await assert.rejects(flash('q', signal), /HTTP 503/)
  mode = 'empty'
  await assert.rejects(flash('q', signal), (error: unknown) => {
    const failure = error as Error & { usage?: { input?: number; output?: number } }
    return /final answer/i.test(failure.message) && failure.usage?.input === 4 && failure.usage?.output === 2
  })
  mode = 'truncated'
  const cut = await flash('q', signal)
  assert.equal(cut.truncated, true)
  assert.equal(cut.text.length, 12000)
  assert.ok(seen())
})
