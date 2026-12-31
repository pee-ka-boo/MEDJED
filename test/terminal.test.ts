import assert from 'node:assert/strict'
import { test } from 'node:test'
import { stripVTControlCharacters } from 'node:util'
import { activeGroups, command, fit, newState, render, wrap, type State } from '../src/ui/terminal.ts'
import { split, wordmark } from '../src/ui/layout.ts'
import { flashUsage, money, windowAt } from '../src/flash.ts'
import { demo } from '../src/demo.ts'
import { run, type Worker, type WorkerReply } from '../src/swarm.ts'

const send = (state: State, text: string, worker: Worker = async () => ({ text: 'ok' })) =>
  command(state, text, () => {}, worker)
const wall = (text: string): number => Date.parse('2026-12-21T' + text + ':00+08:00')
const counts = { prompt_tokens: 1000000, completion_tokens: 1000000, prompt_cache_hit_tokens: 500000, prompt_cache_miss_tokens: 500000 }
const answer = (hour: string): WorkerReply => ({ text: 'yes', usage: flashUsage(counts, wall(hour)) })

test('Flash uses Beijing half-open peak intervals and excludes weekends and published holidays', () => {
  for (const time of ['09:00','11:59','14:00','17:59']) assert.equal(windowAt(wall(time)), 'peak')
  for (const time of ['08:59','12:00','13:59','18:00']) assert.equal(windowAt(wall(time)), 'idle')
  for (const day of ['2026-12-20','2026-10-01','2026-02-17']) {
    assert.equal(windowAt(Date.parse(day + 'T01:30:00Z')), 'idle')
  }
  assert.equal(windowAt(NaN), null)
  assert.equal(money(2), '¥0.00000002')
})

test('2027 Flash rates exclude all holiday weekdays and weekend make-up shifts', () => {
  const daysOff = new Set([
    '01-01', '02-05', '02-08', '02-09', '02-10', '02-11', '02-12', '04-05',
    '05-03', '05-04', '05-05', '06-09', '09-15', '10-01', '10-04', '10-05', '10-06', '10-07',
  ])
  for (let day = 1; day <= 365; day++) {
    const at = new Date(Date.UTC(2027, 0, day, 2)) // Beijing 10:00
    const weekday = at.getUTCDay() >= 1 && at.getUTCDay() <= 5
    const peak = weekday && !daysOff.has(at.toISOString().slice(5, 10))
    assert.equal(windowAt(at.getTime()), peak ? 'peak' : 'idle', at.toISOString())
  }
  const rates = ['2026-12-31', '2027-01-01', '2027-01-04'].map(day =>
    money(flashUsage(counts, Date.parse(day + 'T14:00:00+08:00'))!.units!))
  assert.deepEqual(rates, ['¥9.02', '¥4.51', '¥9.02'])
})

test('each call contributes once, including a failed check across different rate windows', async () => {
  const inputs = ['a','b','a'].map((prompt,i) => ({ id: 'q'+i, prompt, expect: i === 1 ? 'no' : 'yes' }))
  const batch = await run(inputs, async prompt => answer(prompt === 'a' ? '11:59' : '12:00'))
  assert.equal(batch.ok, false)
  assert.equal(batch.usage.reused, 1)
  assert.equal(batch.usage.priced, 2)
  assert.equal(batch.usage.input, 2000000)
  assert.equal(money(batch.usage.idleUnits), '¥4.51')
  assert.equal(money(batch.usage.peakUnits), '¥9.02')
  assert.equal(flashUsage({ ...counts, prompt_cache_hit_tokens: undefined }, wall('10:00'))?.units, undefined)
  assert.equal(flashUsage({ ...counts, prompt_cache_hit_tokens: 9 }, wall('10:00'))?.units, undefined)
  assert.equal(flashUsage({}, wall('10:00')), undefined)
  assert.equal(flashUsage(counts, NaN)?.units, undefined)
})

test('only active workers count, named groups do not leak after a session switch', async () => {
  const s = newState()
  const first = Promise.withResolvers<WorkerReply>()
  const batch = send(s, '/swarm [Docs/Style] read || [Docs/Cover] read || [QA/Check] inspect', () => first.promise)
  assert.deepEqual([...activeGroups(s.jobs)], [['QA',['Check']],['Docs',['Style']]])
  assert(![...activeGroups(s.jobs).values()].flat().includes('Cover'))
  await send(s, '/new')
  first.resolve(answer('09:00'))
  await batch
  assert.equal(s.usage.flash.calls, 0)
  assert.equal(s.jobs.length, 0)
  assert(!s.log.join(' ').includes('Style'))
  await send(s, '/swarm [Docs/Style] read || [Docs/Cover] read', async () => answer('10:00'))
  assert.equal(activeGroups(s.jobs).size, 0)
  assert.equal(s.usage.flash.calls, 1)
  assert.equal(s.usage.flash.reused, 1)
  await send(s, '/consult check')
  assert.equal(s.usage.codex.unknown, 1)
  assert.equal(s.usage.flash.unknown, 0)
  await send(s, '/new')
  assert.deepEqual(s, newState())
})

test('a one-turn split preserves mode, drafts and other sessions', async () => {
  const a = newState(), b = newState()
  a.draft = 'draft'
  await send(a, '/goal Draft release notes')
  await send(a, '/todo Check names')
  await send(a, '/done 1')
  await send(a, '/swarm A || B')
  assert(!a.swarm)
  await send(a, '/swarm on')
  await send(a, '/swarm A || B')
  assert(a.swarm)
  assert.equal(a.draft, 'draft')
  assert.deepEqual(b, newState())
  assert(a.tasks[0].done)
  await send(a, '/usage')
  assert(!stripVTControlCharacters(render(a,80,20)).includes('Check names'))
  await send(a, '/provider codex')
  await send(a, 'A || B')
  assert.equal(a.usage.codex.calls, 2)
})

test('layouts keep cells bounded, strip terminal controls and switch to a compact mark', () => {
  assert.equal(split(92,true).panel, 0)
  assert.equal(split(93,true).panel, 28)
  assert.equal(wordmark(36).length, 1)
  assert.equal(wordmark(70).length, 6)
  assert.deepEqual(wrap('字🙂XY',4), ['字🙂','XY'])
  assert.equal(fit('字🙂a',4), '字🙂')
  const s = newState()
  s.log.push('\x1b[2J\rspoof\u202e')
  for (const columns of [34,65,94,145]) {
    const frame = render(s,columns,24)
    assert.equal(frame.split('\r\n').length,24)
    assert(!frame.includes('\x1b[2J') && !frame.includes('\u202e'))
    for (const row of stripVTControlCharacters(frame).split('\r\n')) assert(row.length < columns)
  }
  const fullMark = render(s, 70, 24).split('\r\n').find(row => row.includes('██▄'))
  assert.ok(fullMark?.includes('\x1b[38;5;179m'))
  assert.ok(!fullMark?.includes('\x1b[1;38;5;25m'))
  const compactMark = render(s, 36, 24).split('\r\n').find(row => row.includes('M E D'))
  assert.ok(compactMark?.includes('\x1b[38;5;179m'))
})

test('a tight demo call budget keeps all four documents in a single bundle', async () => {
  const batch = await demo({ maxCalls: 2 }, 80)
  assert.equal(batch.usage.calls, 1)
  assert(batch.verified)
})

test('/demo 0 reports one local read for the bundle', async () => {
  const s = newState()
  await send(s, '/demo 0')
  assert(s.log.some(line => line.includes('1 local read')))
  assert(!s.log.some(line => line.includes('1 local reads')))
})

test('terminal help no longer advertises Ctrl+C cancellation', async () => {
  const s = newState()
  await send(s, '/help')
  const help = s.log.join('\n')
  assert.match(help, /\/quit exits/)
  assert.doesNotMatch(help, /Ctrl\+C/)
  assert.doesNotMatch(stripVTControlCharacters(render(s, 100, 30)), /Ctrl\+C|\^C/)
})

test('usage sidebar counts Claude calls and the agents tab marks the provider', async () => {
  const s = newState()
  await send(s, '/consult --provider claude Is the layout legible?')
  assert.equal(s.usage.claude.calls, 1)
  assert.equal(s.usage.claude.input, 0)
  const usage = stripVTControlCharacters(render({ ...s, tab: 3, focus: true, panel: true }, 120, 40))
  assert.match(usage, /CLAUDE\s+\/\s+session/)
  const agents = stripVTControlCharacters(render({ ...s, tab: 1, focus: true, panel: true, all: true }, 120, 40))
  assert.match(agents, /\[Claude\]/)
})

test('agents rows use blue normal and red failed dots with white titles', () => {
  const s = newState()
  s.jobs = [
    { turn: 1, group: 'G', name: 'Normal agent', id: 'a1', status: 'running', provider: 'claude' },
    { turn: 2, group: 'G', name: 'Failed agent', id: 'a2', status: 'failed', provider: 'codex', error: 'boom' },
    { turn: 3, group: 'G', name: 'Cancelled agent', id: 'a3', status: 'cancelled', provider: 'flash' },
  ]
  const frame = render({ ...s, tab: 1, focus: true, panel: true, all: true }, 120, 40)
  const rows = frame.split('\r\n')
  const normal = rows.find(row => row.includes('Normal agent')) ?? ''
  const failed = rows.find(row => row.includes('Failed agent')) ?? ''
  const cancelled = rows.find(row => row.includes('Cancelled agent')) ?? ''
  assert.ok(normal.includes('\x1b[38;5;110m ●'), 'normal row uses the blue marker')
  assert.ok(failed.includes('\x1b[38;5;174m ×'), 'failed row uses the red marker and failure glyph')
  assert.ok(cancelled.includes('\x1b[38;5;174m ×'), 'cancelled row uses the red marker and failure glyph')
  assert.ok(normal.includes('\x1b[1;38;5;255m'), 'agent title is bold white')
  assert.ok(!normal.includes('\x1b[48;'), 'agent rows have no filled background')
  assert.ok(normal.endsWith('\x1b[0m'), 'row styling resets before the next row')
  const meta = rows.find(row => row.includes('running') && row.includes('245')) ?? ''
  assert.ok(meta.includes('\x1b[38;5;245m'), 'agent metadata is dim')
  const narrow = render({ ...s, tab: 1, focus: true, panel: true, all: true }, 97, 30)
  const narrowRow = narrow.split('\r\n').find(row => row.includes('Normal agent')) ?? ''
  assert.ok(narrowRow.includes('\x1b[38;5;110m ●'), 'narrow panel keeps the blue marker')
  assert.ok(narrowRow.includes('\x1b[1;38;5;255m'), 'narrow panel keeps the bold white title')
})
