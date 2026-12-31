import { emitKeypressEvents, type Key } from 'node:readline'
import { wordmark, split, canSplit, isSidebarSubagentVisible } from './layout.ts'
import { run, integer } from '../swarm.ts'
import { demo } from '../demo.ts'
import { money } from '../flash.ts'
import { providers, isProvider, isReviewer, workerFor } from '../consult.ts'
import type { Question, RowEvent, RunOptions, Worker } from '../types.ts'

export interface SessionUsage {
  calls: number
  reused: number
  input: number
  output: number
  unknown: number
  unpriced: number
  priced: number
  peakUnits: number
  idleUnits: number
}

export interface TaskItem {
  text: string
  done: boolean
}

export interface Job {
  turn: number
  group: string
  name?: string
  id: string
  status: string
  error?: string
  reusedFrom?: string
  provider?: string
}

export interface State {
  provider: string
  swarm: boolean
  width: number
  draft: string
  log: string[]
  goal: string
  tasks: TaskItem[]
  jobs: Job[]
  turn: number
  local: number
  usage: Record<string, SessionUsage>
  tab: number
  focus: boolean
  panel: boolean
  all: boolean
  scroll: number
  offset: number
  busy: boolean
}

const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
const glyphs = (text: string): string[] => Array.from(segmenter.segment(text), s => s.segment)
export const clean = (text: string): string => text.replace(/[\p{Cc}\p{Bidi_Control}\u2028\u2029]/gu, ' ')
function cells(glyph: string): number {
  if (/^\p{Mark}/u.test(glyph)) return 0
  return /[\u1100-\u115f\u2329\u232a\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe10-\ufe6f\uff01-\uff60\uffe0-\uffe6\u{20000}-\u{3fffd}\p{Emoji_Presentation}\uFE0F]/u.test(glyph) ? 2 : 1
}
export function wrap(text: string, width: number): string[] {
  const lines: string[] = []
  for (const row of text.split('\n')) {
    let line = '', length = 0
    for (const char of glyphs(clean(row))) {
      const size = cells(char)
      if (length + size > width) { lines.push(line); line = ''; length = 0 }
      line += char
      length += size
    }
    lines.push(line)
  }
  return lines
}
export function fit(text: string, width: number, end = false): string {
  const chars = glyphs(clean(text))
  if (end) chars.reverse()
  const out: string[] = []
  let left = width
  for (const char of chars) {
    left -= cells(char)
    if (left < 0) { left += cells(char); break }
    out.push(char)
  }
  return (end ? out.reverse() : out).join('') + ' '.repeat(left)
}

const help = [
  '/demo 0 or /demo 80  ·  local document check',
  '/consult [--provider NAME] QUESTION  ·  English requested, default Codex',
  '/swarm A || B  ·  ask independent questions this turn',
  '/swarm on or off  ·  split subsequent plain input at ||',
  '/provider flash|codex|claude|opencode  ·  plain input and Swarm',
  '/new  ·  clear the session    /groups  ·  active groups',
  '/width N  ·  set parallel limit (1–8)',
  '/goal TEXT  ·  set the local objective',
  '/todo TEXT  ·  add a check     /done N  ·  toggle it',
  '/agents   /usage   /panel   /quit',
  'Tab focuses the sidebar. ← → or 1–4 select a tab.',
  'Ctrl+A shows all jobs. Esc returns to your draft.',
  'PgUp/PgDn scroll. /quit exits.',
]
const tone = (code: string, text: string): string => '\x1b[' + code + 'm' + text + '\x1b[0m'
const gold = (text: string): string => tone('38;5;179', text)
const dim = (text: string): string => tone('38;5;245', text)
const accent = (text: string): string => tone('1;38;5;25', text)
// Agent rows use a two-tone rule: blue normal, red failed.
const blue = (text: string): string => tone('38;5;110', text)
const red = (text: string): string => tone('38;5;174', text)
const strong = (text: string): string => tone('1;38;5;255', text)
const tabs = ['Todo', 'Agents', 'Groups', 'Usage']

interface SideRow {
  text: string
  /** Agent-row marker; painted on the first two cells (space + dot). */
  marker?: 'blue' | 'red'
  tone?: 'strong' | 'dim'
}

const emptyUsage = (): SessionUsage => ({
  calls: 0, reused: 0, input: 0, output: 0, unknown: 0, unpriced: 0,
  priced: 0, peakUnits: 0, idleUnits: 0,
})

const providerBadge = (provider?: string): string =>
  provider === undefined || provider === '' ? '' : ' [' + provider.charAt(0).toUpperCase() + provider.slice(1) + ']'

export function activeGroups(jobs: readonly Job[]): Map<string, string[]> {
  const groups = new Map<string, string[]>()
  for (const job of jobs) {
    if (job.status !== 'running' && job.status !== 'starting') continue
    const name = job.group || 'Batch ' + job.turn
    let members = groups.get(name)
    if (!members) { members = []; groups.set(name, members) }
    members.push(job.name || job.id)
  }
  return groups
}

export function newState(): State {
  return { provider: 'flash', swarm: false, width: 2, draft: '', log: [
    'One brief or independent questions. You choose the split.',
    '/demo runs locally. Plain text goes to Flash on Enter.',
    'Each request starts fresh. /help lists controls.',
  ], goal: '', tasks: [], jobs: [], turn: 0, local: 0,
  usage: Object.fromEntries(providers.map(name => [name, emptyUsage()] as const)),
  tab: 0, focus: false, panel: true, all: false, scroll: 0, offset: 0, busy: false }
}

function sidebar(s: State, width: number, height: number): SideRow[] {
  const jobs = s.all ? s.jobs : s.jobs.filter(job => isSidebarSubagentVisible(job) && job.status !== 'failed')
  const open = s.tasks.filter(t => !t.done).length
  const groups = activeGroups(s.jobs)
  const running = [...groups.values()].reduce((n, names) => n + names.length, 0)
  const counts = [open, running, running, 0]
  const names = (width < 32 ? ['T','A','G','U'] : width < 44 ? ['Do','Agt','Grp','Use'] : tabs).map((name, i) => (s.tab === i ? '›' : '') + name + (counts[i] ? ' ' + counts[i] : '')).join(' ')
  const body: (string | SideRow)[] = []
  if (s.tab === 0) {
    if (s.goal) body.push('Goal', s.goal, '')
    if (!s.tasks.length) body.push('No open checks.', '/todo Add a check')
    s.tasks.forEach((t, i) => body.push((t.done ? '✓ ' : '○ ') + (i+1) + ' ' + t.text))
  } else if (s.tab === 1) {
    body.push(s.all ? 'All recent jobs' : 'Work in progress', '')
    for (const job of [...jobs].sort((a,b) => Number(!!a.error) - Number(!!b.error))) {
      const failed = job.status === 'failed' || job.status === 'cancelled'
      body.push({
        text: (failed ? '×' : '●') + ' #' + job.turn + providerBadge(job.provider) + ' ' + (job.name || job.id),
        marker: failed ? 'red' : 'blue',
        tone: 'strong',
      })
      body.push({ text: job.status + (job.reusedFrom ? ' · ↳ reused ' + job.reusedFrom : ''), tone: 'dim' })
      if (job.error) body.push({ text: job.error, tone: 'dim' })
    }
    if (!jobs.length) body.push('No jobs in this view.')
    body.push('', 'Ctrl+A  All jobs')
  } else if (s.tab === 2) {
    body.push(running + ' active agents', '')
    for (const [name, members] of groups) {
      body.push(name + ' · ' + members.length, ...members.map(m => '  • ' + m), '')
    }
    if (!running) body.push('Ctrl+A  Recent jobs')
  } else {
    for (const [provider, u] of Object.entries(s.usage)) {
      body.push(provider.toUpperCase() + '   /   session', 'Calls        ' + u.calls, 'Reused       ' + u.reused,
        'Known input  ' + u.input, 'Known output ' + u.output, 'Unmetered    ' + u.unknown)
      if (u.unpriced) body.push('Unpriced     ' + u.unpriced)
      if (u.priced) body.push('Est. CNY     ' + money(u.peakUnits + u.idleUnits),
        'Peak         ' + money(u.peakUnits), 'Off-peak     ' + money(u.idleUnits))
      body.push('')
    }
    body.push('LOCAL', 'Demo runs    ' + s.local)
  }
  const lines: SideRow[] = body.flatMap(item => {
    const row = typeof item === 'string' ? { text: item } : item
    return wrap(row.text, width - 2).map((text, index) => ({
      ...row,
      text,
      ...(index === 0 && row.marker !== undefined ? { marker: row.marker } : { marker: undefined }),
    }))
  })
  s.offset = Math.max(0, Math.min(s.offset, lines.length - height + 3))
  return [{ text: names }, { text: '─'.repeat(width) }, ...lines.slice(s.offset, s.offset + height - 3)]
}

export function render(s: State, cols: number, rows: number): string {
  const width = Math.max(1, cols-1)
  if (width < 31 || rows < 9) return fit('Resize terminal', width)
  const full = s.focus && !canSplit(width)
  const { chat, panel } = split(width, s.panel)
  const height = rows - 4
  const left: string[] = []
  const push = (text: string, style: (text: string) => string = t => t) => left.push(style(fit(text, chat)))
  if (rows >= 19) {
    for (const [a, b] of wordmark(chat)) {
      left.push(gold('  ' + a) + gold(fit('  ' + b, chat - a.length - 2)))
    }
    push('')
  }
  const lines: string[] = []
  // Bound work per repaint even when the history holds long model replies.
  for (let i = s.log.length - 1; i >= 0 && lines.length < height + s.scroll; --i) {
    lines.unshift(...wrap(s.log[i], chat-3))
  }
  const space = height - left.length
  s.scroll = Math.max(0, Math.min(s.scroll, lines.length - space))
  for (const line of lines.slice(Math.max(0, lines.length - space - s.scroll), lines.length - s.scroll)) {
    push('  ' + line, line.startsWith('›') ? gold : line.startsWith('!') ? accent : t => t)
  }
  while (left.length < height) push('')
  const sideWidth = full ? width : panel
  const right = full || panel ? sidebar(s, sideWidth, height) : []
  const out = [accent(fit('  MEDJED   /   ' + (s.swarm ? 'SWARM' : 'SOLO') + '   ·   ' + s.provider + '   ·   limit ' + s.width +
    (s.busy ? '   ·   running' : '   ·   ready') + (s.goal ? '   /   ' + s.goal : ''), width))]
  for (let i = 0; i < height; i++) {
    const row = right[i]
    const fitted = fit(' ' + (row?.text ?? ''), sideWidth)
    let side = ''
    if (right.length) {
      if (i === 0) side = (s.focus ? accent : gold)(fitted)
      else if (i === 1) side = dim(fitted)
      else if (row?.marker !== undefined) {
        const head = (row.marker === 'red' ? red : blue)(fitted.slice(0, 2))
        const tail = fitted.slice(2)
        side = head + (row.tone === 'strong' ? strong(tail) : row.tone === 'dim' ? dim(tail) : tail)
      } else {
        side = (row?.tone === 'strong' ? strong : row?.tone === 'dim' ? dim : (t: string) => t)(fitted)
      }
    }
    out.push(full ? side : left[i] + (panel ? dim('│') + side : ''))
  }
  out.push(dim('─'.repeat(width)))
  out.push(gold(' › ') + fit(s.draft + (s.focus ? '' : '▏'), width-3, true))
  out.push(dim(fit(s.focus ? ' ← →  Tabs   Esc  Draft   PgUp/Dn  Scroll'
    : ' Tab  Sidebar   ^A  Jobs   /help   /quit' + (s.scroll ? '   ↑ ' + s.scroll : ''), width)))
  return out.join('\r\n')
}

export function questions(text: string, splitInput: boolean): Question[] {
  const parts = splitInput ? text.split('||') : [text]
  return parts.map((prompt, i) => ({ id: 'q' + (i+1), prompt: prompt.trim() }))
}

export async function command(s: State, input: string, redraw: () => void, provider?: Worker): Promise<void> {
  const [name] = input.split(/\s+/)
  let arg = input.slice(name.length).trim()
  function select(tab: number): void {
    s.tab = tab
    s.focus = s.panel = true
    s.offset = 0
    s.all = false
  }
  switch (name) {
    case '/new': Object.assign(s, newState()); return
    case '/provider':
      if (!isProvider(arg)) throw Error('Choose ' + providers.join(', '))
      s.provider = arg; return
    case '/help': s.log.push(...help); return
    case '/goal': s.goal = arg; return
    case '/todo':
      if (!arg) throw Error('Supply a check')
      s.tasks.push({ text: arg, done: false }); select(0); return
    case '/done': {
      const row = s.tasks[integer(Number(arg), s.tasks.length, 'Task number')-1]
      row.done = !row.done
      return
    }
    case '/agents': select(1); return
    case '/groups': select(2); return
    case '/usage': select(3); return
    case '/panel': s.panel = !s.panel; return
    case '/width': s.width = integer(Number(arg), 8, 'Width'); return
    case '/swarm':
      if (!arg || ['on','off'].includes(arg)) {
        s.swarm = arg ? arg === 'on' : !s.swarm
        return
      }
      break
    case '/demo': if (!['','0','80'].includes(arg)) throw Error('Try /demo 0 or /demo 80'); break
    case '/consult': break
    default: if (name.startsWith('/')) throw Error('Unknown command. See /help')
  }
  const local = name === '/demo'
  let source = s.provider
  if (name === '/consult') {
    source = 'codex'
    if (arg.startsWith('--')) {
      const match = /^--provider\s+(\S+)\s+(.+)$/u.exec(arg)
      if (!match || !isReviewer(match[1])) throw Error('Use /consult --provider codex|claude|opencode QUESTION')
      source = match[1]
      arg = match[2]
    }
  }
  const turn = ++s.turn
  const session = s.jobs
  const group = local ? 'Document checks' : (s.goal || (source === 'flash' ? 'Flash' : 'Consult · ' + source))
  const options: RunOptions = { concurrency: s.width, onChange(row: RowEvent) {
    if (s.jobs !== session) return
    const existing = s.jobs.find(job => job.turn === turn && job.id === row.id)
    const job: Job = {
      turn, group: row.group || group, name: row.name, id: row.id, status: row.status,
      error: row.error, reusedFrom: row.reusedFrom, provider: local ? 'local' : source,
    }
    if (existing) Object.assign(existing, job)
    else s.jobs.unshift(job)
    redraw()
  } }
  const labelEnabled = name === '/swarm' || (s.swarm && name !== '/consult')
  const tasks = questions(name.startsWith('/') ? arg : input, name === '/swarm' || (name !== '/consult' && s.swarm))
  if (!local) for (const task of tasks) {
    const match = /^\[([^\]]{1,28})\/([^\]]{1,28})\]\s+(.+)$/u.exec(task.prompt)
    if (match && labelEnabled) {
      task.group = match[1]
      task.name = match[2]
      task.prompt = match[3]
    } else if (labelEnabled && /^\[[^\]]*\/[^\]]*\]/u.test(task.prompt)) {
      throw Error('Use [Group/Name] with 1–28 characters per part.')
    }
  }
  const batch = local ? await demo(options, Number(arg || 80)) : await run(tasks, provider ?? workerFor(source), options)
  if (s.jobs !== session) return
  if (local) s.local++
  else for (const key of Object.keys(s.usage[source]) as (keyof SessionUsage)[]) s.usage[source][key] += batch.usage[key]
  for (const row of batch.results) {
    s.log.push((row.ok ? '✓ ' : '! ') + (row.name || row.id) + (row.verified ? '  verified' : row.ok ? '  unchecked' : '  ' + row.status))
    s.log.push(row.ok ? row.report! : row.error!)
  }
  const callLabel = local
    ? batch.usage.calls === 1 ? ' local read' : ' local reads'
    : ' ' + source + ' calls'
  s.log.push('#' + turn + '   ' + batch.elapsedMs + ' ms  ·  ' + batch.usage.calls +
    callLabel + '  ·  ' + batch.usage.reused + ' reused')
  s.jobs.splice(200)
  s.log.splice(0, Math.max(0, s.log.length - 200))
}

export function start(): void {
  const { stdin, stdout } = process
  const s = newState()
  let closed = false
  let scheduled = false
  function draw(): void {
    if (!closed) stdout.write('\x1b[H' + render(s, stdout.columns, stdout.rows).replaceAll('\r\n','\x1b[K\r\n') + '\x1b[J')
  }
  function refresh(): void {
    if (scheduled) return
    scheduled = true
    setImmediate(() => { scheduled = false; draw() })
  }
  function quit(): void {
    if (closed) return
    closed = true
    stdin.setRawMode(false)
    stdin.pause()
    stdout.write('\x1b[?2004l\x1b[?25h\x1b[?1049l')
  }
  stdin.setRawMode(true)
  emitKeypressEvents(stdin)
  stdout.write('\x1b[?1049h\x1b[?25l\x1b[?2004h')
  // Restore the terminal for termination signals, then let the signal keep
  // its default disposition: the keys and signals no longer cancel work.
  for (const name of ['SIGINT','SIGTERM','SIGHUP'] as const) {
    const stop = (): void => {
      quit()
      process.removeListener(name, stop)
      process.kill(process.pid, name)
    }
    process.once(name, stop)
  }
  process.once('exit', quit)
  stdout.on('resize', refresh)
  let paste = false
  stdin.on('keypress', async (str: string, key: Key) => {
    if (closed) return
    const name = key.name ?? ''
    if (name === 'paste-start') { paste = true; return }
    if (name === 'paste-end') { paste = false; return }
    if (paste) s.draft = (s.draft + clean(str || '')).slice(0, 32768)
    else if (key.ctrl && name === 'a') {
      s.all = s.focus = s.panel = true; s.tab = 1; s.offset = 0
    } else if (name === 'escape' || name === 'tab' && s.focus) {
      s.focus = false; s.all = false; s.offset = 0
    } else if (name === 'tab') {
      s.focus = s.panel = true
    } else if (name === 'pageup' || name === 'pagedown') {
      const move = name === 'pageup' ? 1 : -1
      if (s.focus) s.offset -= move * 4
      else s.scroll += move * 4
    } else if (s.focus) {
      if (['left','right','1','2','3','4'].includes(name)) {
        s.tab = name === 'left' ? (s.tab+3)%4 : name === 'right' ? (s.tab+1)%4 : Number(name)-1
        s.all = false; s.offset = 0
      }
    } else if (name === 'backspace') s.draft = glyphs(s.draft).slice(0,-1).join('')
    else if (key.ctrl && name === 'u') s.draft = ''
    else if (name === 'return' || name === 'enter') {
      const input = s.draft.trim()
      if (!input || s.busy) return
      if (input === '/quit') return quit()
      s.draft = ''; s.scroll = 0; s.busy = true
      s.log.push('› ' + input)
      try { await command(s, input, refresh) }
      catch (err) { s.log.push('! ' + (err as Error).message) }
      finally { s.busy = false }
    } else if (str && !key.ctrl && !key.meta) s.draft = (s.draft + clean(str)).slice(0, 32768)
    refresh()
  })
  stdin.resume()
  draw()
}
