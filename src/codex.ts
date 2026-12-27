import { asRecord, type ParsedAnswer, type Usage } from './types.ts'

export interface CodexUsage {
  input_tokens: number
  cached_input_tokens?: number
  output_tokens: number
}

export interface CodexItem {
  type?: string
  text?: string
  phase?: string | null
}

export interface CodexEvent {
  type?: string
  usage?: CodexUsage
  item?: CodexItem
  message?: string
}

const NOTICE_ITEMS = ['agent_message', 'reasoning', 'error', 'todo_list']
// Codex retries a dropped stream in place and emits top-level `error` notices
// such as "Reconnecting... 1/5" while it does. Those notices are progress
// updates, not turn failures; other top-level `error` events stay fatal.
const RECONNECT_NOTICE = /^reconnecting\b/iu

export function parseEvents(output: string, exit: number | null): ParsedAnswer {
  let text: unknown = ''
  let failed = false
  let completed = false
  let usage: Usage | undefined
  for (const line of output.split('\n')) {
    if (!line.trim()) continue
    let raw: unknown
    try { raw = JSON.parse(line) } catch { throw Error('Invalid Codex event stream') }
    const event = asRecord(raw) as CodexEvent
    if (!event.type || completed) throw Error('Unexpected Codex event')
    const item = event.item
    if (item && !NOTICE_ITEMS.some(type => type === item.type)) failed = true
    if (event.type === 'turn.failed') failed = true
    else if (event.type === 'error') {
      const notice = typeof event.message === 'string' ? event.message.trim() : ''
      if (!RECONNECT_NOTICE.test(notice)) failed = true
    }
    if (event.type === 'turn.completed' || event.type === 'turn.failed') {
      if (event.usage) usage = { input: event.usage.input_tokens, output: event.usage.output_tokens }
      completed = event.type === 'turn.completed'
    }
    if (event.type === 'item.completed' && item?.type === 'agent_message' &&
        (item.phase == null || item.phase === 'final_answer')) text = item.text
  }
  if (exit !== 0 || failed || !completed || typeof text !== 'string' || !text.trim()) {
    throw Object.assign(Error('Codex did not finish a valid turn. Check CLI version and sign-in.'), { usage })
  }
  return { text: text.slice(0, 12000).replace(/[\uD800-\uDBFF]$/u, ''), truncated: text.length > 12000, usage }
}
