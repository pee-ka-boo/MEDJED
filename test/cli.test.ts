import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test, type TestContext } from 'node:test'
import { fileURLToPath } from 'node:url'
import { parseEvents } from '../src/codex.ts'

const message = (text: string, phase?: string) => ({ type: 'item.completed', item: { type: 'agent_message', text, phase } })
const encode = (...events: unknown[]): string => events.map(e => JSON.stringify(e)).join('\n')
const completed = { type: 'turn.completed', usage: { input_tokens: 7, cached_input_tokens: 3, output_tokens: 2 } }
const final = message('blue', 'final_answer')
const progress = message('working', 'commentary')

test('uses final Codex text, allows nonfatal notices and counts cached input only once', () => {
  const notice = { type: 'item.completed', item: { type: 'error' } }
  const result = parseEvents(encode(progress, notice, final, completed), 0)
  assert.equal(result.text, 'blue')
  assert.equal(result.usage?.input, 7)
  assert.equal(result.usage?.output, 2)
  assert.equal(result.truncated, false)
  assert.equal(parseEvents(encode(message('legacy'), completed), 0).text, 'legacy')
})

test('transient reconnect notices do not fail a completed turn', () => {
  const notice = { type: 'error', message: 'Reconnecting... 1/5' }
  const result = parseEvents(encode(notice, final, completed), 0)
  assert.equal(result.text, 'blue')
  // A non-reconnect error stays fatal, and a notice followed by turn.failed still fails.
  assert.throws(() => parseEvents(encode({ type: 'error', message: 'stream error: broken pipe' }, final, completed), 0))
  assert.throws(() => parseEvents(encode(notice, { type: 'turn.failed' }), 0))
})

test('process success cannot mask fatal, incomplete or malformed streams', () => {
  for (const stream of [
    encode({ type: 'error' }, final, completed), encode(final, { type: 'turn.failed' }),
    encode(progress, completed), encode(final), encode(completed, final), encode(message(' '), completed),
    'broken JSON\n' + encode(final, completed),
  ]) assert.throws(() => parseEvents(stream, 0))
  assert.throws(() => parseEvents(encode(final, completed), 1))
})

const cli = fileURLToPath(new URL('../src/cli.ts', import.meta.url))

// The child can resolve only this fixture on PATH. It has no provider configuration.
function fixture(t: TestContext, install = true) {
  const root = mkdtempSync(join(tmpdir(), 'medjed-cli-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  if (install) writeFileSync(join(root, 'codex'), '#!' + process.execPath + '\n' + [
    'const { readFileSync } = require("node:fs")',
    'const body = readFileSync(0, "utf8")',
    'if (!body.startsWith("Answer in English only.") || process.env.LANGUAGE !== "en") process.exit(9)',
    'const prompt = JSON.parse(body.split("\\n").at(-1))',
    'const args = process.argv.slice(2)',
    'const required = ["exec", "--json", "--ephemeral", "--ignore-user-config", "--no-subagents", "--no-read-memories"]',
    'if (required.some(arg => !args.includes(arg)) || args.at(-1) !== "-") process.exit(10)',
    'if (args[args.indexOf("--sandbox")+1] !== "read-only" || args[args.indexOf("--web-search")+1] !== "disabled") process.exit(11)',
    'if (process.cwd() === process.env.HOME || process.env.FIXTURE_PARENT || args.includes(prompt)) process.exit(12)',
    'const emit = event => console.log(JSON.stringify(event))',
    'if (prompt === "failure") emit({ type: "error", message: "fixture diagnostic" })',
    'const text = prompt === "overflow" ? "x".repeat(12001) : prompt.toUpperCase()',
    'emit({ type: "item.completed", item: { type: "agent_message", text, phase: "final_answer" } })',
    'emit(' + JSON.stringify(completed) + ')',
  ].join('\n'), { mode: 0o700 })

  return (args: string[], input = '', status = 0) => {
    const result = spawnSync(process.execPath, [cli, ...args], {
      cwd: root, env: { HOME: root, TMPDIR: root, PATH: root, FIXTURE_PARENT: 'parent' },
      input, encoding: 'utf8', timeout: 10000,
    })
    assert.ifError(result.error)
    assert.equal(result.status, status, result.stderr || result.stdout.slice(0, 250))
    assert.deepEqual(readdirSync(root), install ? ['codex'] : [])
    return result
  }
}

test('noninteractive help and the demo work with no external executable', t => {
  const launch = fixture(t, false)
  assert.match(launch([]).stdout, /MEDJED/)
  const result = JSON.parse(launch(['demo', '--wait', '0']).stdout)
  assert.equal(result.verified, true)
  assert.equal(result.usage.calls, 1)
})

test('CLI reports invalid input before provider dispatch', t => {
  const launch = fixture(t, false)
  for (const input of ['bad', '{}', '{"questions":[]}', ' '.repeat(262145)]) {
    const result = launch(['swarm'], input, 2)
    assert.equal(result.stdout, '')
    assert.match(result.stderr, /MEDJED/)
  }
  launch(['demo', '--wait', '999'], '', 2)
  launch(['ask', '--concurrency', '0', 'question'], '', 2)
})

test('ask passes a literal prompt over stdin and cleans its scratch directory', t => {
  const launch = fixture(t)
  const prompt = 'red & blue | 2 + 5'
  const result = JSON.parse(launch(['ask','--provider','codex', prompt]).stdout)
  assert.equal(result.results[0].report, prompt.toUpperCase())
  assert.equal(result.ok, true)
  assert.equal(result.verified, false)
  assert.equal(result.usage.input, 7)
})

test('delegation rejects fatal and cut responses while retaining successful rows and usage', t => {
  const launch = fixture(t)
  const questions = ['blue','failure','overflow'].map(prompt => ({ id: prompt, prompt }))
  const child = launch(['delegate','consult','--concurrency','2'], JSON.stringify({ questions }), 1)
  const batch = JSON.parse(child.stdout)
  assert.equal(batch.complete, false)
  assert.equal(batch.ok, false)
  assert.deepEqual(batch.results.map((row: { ok: boolean }) => row.ok), [true,false,false])
  assert.equal(batch.results[1].report, undefined)
  assert.equal(batch.results[2].truncated, true)
  assert.equal(batch.results[2].report.length, 12000)
  assert.equal(batch.usage.input, 21)
  assert.equal(batch.usage.output, 6)
  assert.equal(batch.usage.unknown, 0)
  assert.doesNotMatch(child.stdout + child.stderr, /fixture diagnostic/)
})

test('two CLI plans cannot reuse another session’s answers or counters', t => {
  const launch = fixture(t)
  for (const prompt of ['blue', 'red']) {
    const questions = [{ id: 'colour', prompt, expect: prompt.toUpperCase() }]
    const batch = JSON.parse(launch(['swarm','--provider','codex'], JSON.stringify({ questions })).stdout)
    assert.equal(batch.verified, true)
    assert.equal(batch.usage.reused, 0)
    assert.equal(batch.usage.input, 7)
    assert.equal(batch.results[0].report, prompt.toUpperCase())
  }
})

test('missing Codex is an explicit failure without fallback to another provider', t => {
  const result = JSON.parse(fixture(t, false)(['delegate','consult'], JSON.stringify({
    questions: [{ id: 'a', prompt: 'hello' }],
  }), 1).stdout)
  assert.match(result.results[0].error, /unavailable/i)
  assert.equal(result.usage.unknown, 1)
})
