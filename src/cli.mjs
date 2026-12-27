#!/usr/bin/env node
import { parseArgs } from 'node:util'
import { run } from './swarm.mjs'
import { providers, reviewers, workerFor } from './consult.mjs'
import { demo } from './demo.mjs'

const help = 'MEDJED   /   Swarm terminal harness\n\n' +
  '  node src/cli.mjs                              interactive terminal\n' +
  '  node src/cli.mjs demo [--wait 0|80]           four local documents\n' +
  '  node src/cli.mjs ask "question"               one Flash turn\n' +
  '  node src/cli.mjs swarm < plan.json            dependency graph via Flash\n' +
  '  node src/cli.mjs delegate consult < plan.json English consultation (default Codex)\n\n' +
  'Options: --provider flash|codex|claude|opencode (consult excludes flash)\n  --concurrency 1..8   --max-calls 1..32   --timeout 1..900000 (ms)\n' +
  'Send only information suitable for your provider. See README.md for the schema.'

async function readPlan() {
  if (process.stdin.isTTY) throw Error('Pipe a questions JSON object on stdin')
  const buffers = []
  let size = 0
  for await (const chunk of process.stdin) {
    if ((size += chunk.length) > 262144) throw Error('Plan exceeds 256 KiB')
    buffers.push(chunk)
  }
  let plan
  try { plan = JSON.parse(Buffer.concat(buffers).toString()) }
  catch { throw Error('Expected a JSON plan on stdin') }
  if (!plan?.questions || Object.keys(plan).length !== 1) throw Error('Expected only the questions field')
  return plan.questions
}

async function main() {
  const { values, positionals: args } = parseArgs({ allowPositionals: true, options: {
    provider: { type: 'string' }, help: { type: 'boolean', short: 'h' }, concurrency: { type: 'string' }, 'max-calls': { type: 'string' },
    timeout: { type: 'string' }, wait: { type: 'string' },
  } })
  if (values.help || !process.argv[2] && (!process.stdin.isTTY || !process.stdout.isTTY)) return console.log(help)
  if (!process.argv[2]) return (await import('./ui/terminal.mjs')).start()
  const controller = new AbortController()
  const opts = { signal: controller.signal }
  for (const [flag, field] of [['concurrency','concurrency'],['timeout','timeout'],['max-calls','maxCalls']]) {
    if (values[flag] !== undefined) opts[field] = Number(values[flag])
  }
  const command = args[0]
  if (values.wait !== undefined && (command !== 'demo' || !['0','80'].includes(values.wait))) {
    throw Error('Use --wait 0 or --wait 80 with demo')
  }
  const allowed = command === 'delegate' ? reviewers : command === 'demo' ? [] : providers
  if (values.provider !== undefined && !allowed.includes(values.provider)) throw Error('Invalid provider for this command')
  const provider = values.provider ?? (command === 'delegate' ? 'codex' : 'flash')
  let tasks
  if (command === 'ask') tasks = [{ id: 'answer', prompt: args.slice(1).join(' ') }]
  else if (args.join(' ') === 'swarm' || args.join(' ') === 'delegate consult') tasks = await readPlan()
  else if (command !== 'demo' || args.length !== 1) throw Error('Invalid command. See --help')
  const cancel = () => controller.abort()
  process.on('SIGINT', cancel)
  process.on('SIGTERM', cancel)
  try {
    const result = tasks ? await run(tasks, workerFor(provider), opts) : await demo(opts, Number(values.wait ?? 80))
    result.provider = tasks ? provider : 'local'
    console.log(JSON.stringify(result, null, 2))
    process.exitCode = controller.signal.aborted ? 130 : result.ok ? 0 : 1
  } finally {
    process.off('SIGINT', cancel)
    process.off('SIGTERM', cancel)
  }
}

main().catch(err => {
  console.error('MEDJED:', err.message)
  process.exitCode = 2
})
