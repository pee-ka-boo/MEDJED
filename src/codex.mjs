export function parseEvents(output, exit) {
  let text = '', failed = false, completed = false, usage
  for (const line of output.split('\n')) {
    if (!line.trim()) continue
    let event
    try { event = JSON.parse(line) } catch { throw Error('Invalid Codex event stream') }
    if (!event?.type || completed) throw Error('Unexpected Codex event')
    if (event.item && !['agent_message','reasoning','error','todo_list'].includes(event.item.type)) failed = true
    if (event.type === 'error' || event.type === 'turn.failed') failed = true
    if (event.type === 'turn.completed' || event.type === 'turn.failed') {
      if (event.usage) usage = { input: event.usage.input_tokens, output: event.usage.output_tokens }
      completed = event.type === 'turn.completed'
    }
    const msg = event.item
    if (event.type === 'item.completed' && msg?.type === 'agent_message' &&
        (msg.phase == null || msg.phase === 'final_answer')) text = msg.text
  }
  if (exit !== 0 || failed || !completed || typeof text !== 'string' || !text.trim()) {
    throw Object.assign(Error('Codex did not finish a valid turn. Check CLI version and sign-in.'), { usage })
  }
  return { text: text.slice(0, 12000).replace(/[\uD800-\uDBFF]$/u, ''), truncated: text.length > 12000, usage }
}
