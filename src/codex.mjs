import { spawn } from 'node:child_process'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const flags = ['exec', '--json', '--ephemeral', '--ignore-user-config', '--color', 'never',
  '--sandbox', 'read-only', '--skip-git-repo-check', '--no-subagents', '--no-read-memories',
  '--web-search', 'disabled', '-']

export function parseEvents(output, exit) {
  let text = '', failed = false, completed = false, usage
  for (const line of output.split('\n')) {
    if (!line.trim()) continue
    let event
    try { event = JSON.parse(line) } catch { throw Error('Invalid Codex event stream') }
    if (!event?.type || completed) throw Error('Unexpected Codex event')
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

export async function consult(prompt, signal) {
  const cwd = await mkdtemp(join(tmpdir(), 'medjed-'))
  try {
    signal.throwIfAborted()
    const env = Object.fromEntries(['HOME','PATH','LANG','TMPDIR','HTTPS_PROXY','HTTP_PROXY','NO_PROXY']
      .filter(name => process.env[name]).map(name => [name, process.env[name]]))
    return await new Promise((resolve, reject) => {
      const child = spawn('codex', flags, { cwd, env, detached: process.platform !== 'win32' })
      let failure, size = 0, timer
      const chunks = []
      function send(name) {
        if (!child.pid) return
        try {
          if (process.platform === 'win32') child.kill(name)
          else process.kill(-child.pid, name)
        } catch (err) { if (err.code !== 'ESRCH') failure = err }
      }
      function stop(reason) {
        if (timer) return
        failure = reason
        send('SIGTERM')
        timer = setTimeout(() => send('SIGKILL'), 1000)
      }
      const abort = () => stop(signal.reason)
      signal.addEventListener('abort', abort, { once: true })
      child.on('error', err => { failure = Error(err.code === 'ENOENT' ? 'Codex CLI unavailable' : 'Cannot start Codex') })
      child.stderr.resume()
      child.stdout.on('data', chunk => {
        size += chunk.length
        if (size > 2_000_000) stop(Error('Codex event limit exceeded'))
        else chunks.push(chunk)
      })
      child.on('close', code => {
        clearTimeout(timer)
        signal.removeEventListener('abort', abort)
        if (failure) return reject(failure)
        try { resolve(parseEvents(Buffer.concat(chunks).toString(), code)) }
        catch (err) { reject(err) }
      })
      child.stdin.on('error', () => {})
      child.stdin.end(prompt)
    })
  } finally {
    await rm(cwd, { recursive: true, force: true })
  }
}
