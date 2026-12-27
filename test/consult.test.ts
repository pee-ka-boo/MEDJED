import { strict as assert } from 'node:assert'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test, type TestContext } from 'node:test'
import { fileURLToPath } from 'node:url'
import { parseClaude, parseOpenCode, reviewers, workerFor } from '../src/consult.ts'
import { parseEvents } from '../src/codex.ts'
import { run } from '../src/swarm.ts'
import { command, newState } from '../src/ui/terminal.ts'

const claude = { type:'result', subtype:'success', is_error:false, stop_reason:'end_turn', num_turns:1,
  result:'Blue', usage:{ input_tokens:5, output_tokens:4, cache_creation_input_tokens:2, cache_read_input_tokens:3 } }
const encode = (...events: unknown[]): string => events.map(x => JSON.stringify(x)).join('\n')
const event = (type: string, data: Record<string, unknown> = {}) =>
  ({ type, sessionID:'session', part:{ sessionID:'session', messageID:'message', ...data } })
const start = event('step_start')
const first = event('text', { text:'Bl' })
const last = event('text', { text:'ue' })
const tokens = { input:5, output:3, reasoning:1, cache:{ read:3, write:2 } }
const end = event('step_finish', { reason:'stop', tokens })

test('Claude result checks error, turn count, stop reason and cache accounting', () => {
  const result = parseClaude(encode(claude),0)
  assert.deepEqual(result.usage,{input:10,output:4})
  assert.equal(result.text,'Blue')
  assert.equal(parseClaude(encode({...claude,stop_reason:'max_tokens'}),0).truncated,true)
  for (const changes of [{permission_denials:[]}, {permission_denials:null}, {subagent_stats:{spawned:0}},
    {subagent_stats:null}, {terminal_reason:'completed'}, {terminal_reason:null}]) {
    assert.equal(parseClaude(encode({...claude,...changes}),0).text,'Blue')
  }
  for (const changes of [{is_error:true}, {num_turns:2}, {stop_reason:null}, {stop_reason:'tool_use'},
    {permission_denials:[{}]}, {permission_denials:{}}, {permission_denials:'none'},
    {subagent_stats:[]}, {subagent_stats:{spawned:1}}, {subagent_stats:{spawned:false}},
    {subagent_stats:{spawned:'0'}}, {terminal_reason:'max_turns'}, {terminal_reason:''},
    {terminal_reason:false}, {subtype:'error_max_turns'}, {result:''}]) {
    assert.throws(() => parseClaude(encode({...claude,...changes}),0), (err: unknown) =>
      err instanceof Error && 'usage' in err && (err.usage as { output?: number } | undefined)?.output === 4)
  }
  assert.throws(() => parseClaude(encode(claude),1))
  assert.throws(() => parseClaude(encode(claude,claude),0))
})

test('OpenCode reconciles late text once and accounts for cache and reasoning', () => {
  const time = Date.parse('2027-01-01T10:00:00+08:00')
  const result = parseOpenCode(encode(start,first,end,last),0,time)
  assert.equal(result.text,'Blue')
  const retry = { type:'retry', sessionID:'session', messageID:'message' }
  assert.equal(parseOpenCode(encode(start,retry,first,end),0,time).usage,undefined)
  assert.throws(() => parseOpenCode(encode(start,{...retry,sessionID:'other'},first,end),0,time))
  assert.deepEqual(result.usage,{input:10,output:4,window:'idle',hit:3,units:2306})
  assert.equal(parseOpenCode(encode(start, first, event('step_finish',{ reason:'length' })),0).truncated,true)
  for (const rows of [[first,end],[start,end],[start,first],[start,first,end,end],
    [start,first,{'type':'error'},end],[start,first,event('tool_use'),end],
    [start,first,{...last,sessionID:'other'},end], [start,first,event('text',{ messageID:'other',text:'X' }),end],
    [start,first,event('step_finish',{reason:'tool-calls'})]]) {
    assert.throws(() => parseOpenCode(encode(...rows),0))
  }
  assert.throws(() => parseOpenCode(encode(start,first,end),1))
})

test('Codex rejects unexpected tool use even with a successful final message', () => {
  assert.throws(() => parseEvents(encode({type:'item.completed',item:{ type:'command_execution' }},
    {type:'item.completed',item:{type:'agent_message',text:'Blue'}},{type:'turn.completed'}),0))
})

test('invalid English input aborts the whole plan before dispatch, Flash stays multilingual', async () => {
  for (const name of reviewers) {
    let dispatched = false
    await assert.rejects(run([{id:'first',prompt:'Valid'},{id:'next',prompt:'中文'}],
      workerFor(name), { onChange(){dispatched=true} }),/English/)
    assert.equal(dispatched,false)
  }
  assert.equal(workerFor('flash').validatePrompt,undefined)
})

function fixture(t: TestContext) {
  const root = mkdtempSync(join(tmpdir(),'medjed-headless-'))
  t.after(() => rmSync(root,{recursive:true,force:true}))
  for (const name of reviewers) {
    const response = name === 'opencode' ? encode(start,first,last,end) : name === 'claude' ? encode(claude) :
      encode({type:'item.completed',item:{type:'agent_message',text:'Blue'}},{type:'turn.completed',usage:{input_tokens:10,output_tokens:4}})
    writeFileSync(join(root,name),'#!'+process.execPath+'\n'+[
      'const body = require("node:fs").readFileSync(0,"utf8")',
      'const args = process.argv.slice(2), env = process.env',
      'const name = '+JSON.stringify(name),
      'if (!body.startsWith("Answer in English only.") || env.LANGUAGE!=="en" || env.LC_ALL!=="C.UTF-8") process.exit(7)',
      'if (args.join(" ").includes("private question") || env.UNRELATED || env.OPENAI_API_KEY) process.exit(8)',
      'if ((name==="opencode") !== Boolean(env.DEEPSEEK_API_KEY) || (name==="claude") !== Boolean(env.ANTHROPIC_API_KEY)) process.exit(9)',
      'if (name==="opencode") {',
      ' const cfg = JSON.parse(env.OPENCODE_CONFIG_CONTENT)',
      ' if (env.HOME!==process.cwd() || cfg.agents.auto.permissions[0].effect!=="deny" || !args.includes("--standalone") || !args.includes("--archived") || !args.includes("deepseek/deepseek-flash") || args.includes("--auto")) process.exit(10)',
      '}',
      'if (name==="claude" && (!args.includes("--safe-mode") || !args.includes("--no-session-persistence") || args[args.indexOf("--tools")+1]!=="" || !args.includes("--strict-mcp-config"))) process.exit(11)',
      'if (name==="codex" && (!args.includes("shell_tool") || !args.includes("read-only"))) process.exit(12)',
      'const output = '+JSON.stringify(response),
      'if (body.includes("hang-fixture")) setTimeout(()=>{},5000)',
      'else if (body.includes("oversize")) process.stdout.write("x".repeat(2100000))',
      'else console.log(body.includes("wrong language") ? output.replace("Blue","蓝色").replace("Bl","蓝色") : output)',
    ].join('\n'),{mode:0o700})
  }
  return (name: string, prompt: string, status: number, extra: string[] = []) => {
    const env = { HOME:root,TMPDIR:root,PATH:root,UNRELATED:'fixture',OPENAI_API_KEY:'fixture',
      ANTHROPIC_API_KEY:'fixture',DEEPSEEK_API_KEY:'fixture' }
    const cli = fileURLToPath(new URL('../src/cli.ts',import.meta.url))
    const response = spawnSync(process.execPath,[cli,'delegate','consult','--provider',name,...extra], {
      cwd:root,env,input:JSON.stringify({questions:[{id:'one',prompt,expect:'Blue'},{id:'copy',prompt}]}),
      encoding:'utf8',timeout:5000,
    })
    assert.ifError(response.error)
    assert.equal(response.status,status,response.stderr || response.stdout.slice(0,400))
    assert.deepEqual(readdirSync(root).sort(),[...reviewers].sort())
    return JSON.parse(response.stdout)
  }
}

test('all headless providers use isolated stdin, reject foreign script output and preserve usage on rejection', t => {
  const launch = fixture(t)
  for (const name of reviewers) {
    const batch = launch(name,'private question',0)
    assert.equal(batch.provider,name)
    assert.equal(batch.usage.calls,1)
    assert.equal(batch.usage.reused,1)
    assert.equal(batch.results[0].verified,true)
    const rejected = launch(name,'wrong language',1)
    assert.match(rejected.results[0].error,/English/)
    assert.equal(rejected.results[0].report,undefined)
    assert.equal(rejected.usage.input,10)
  }
})

test('timeouts and event limits release temporary working directories', t => {
  const launch = fixture(t)
  assert.equal(launch('claude','hang-fixture',1,['--timeout','250']).results[0].status,'cancelled')
  assert.match(launch('opencode','oversize',1).results[0].error,/limit/)
})

test('TUI one-off reviewer selection does not change the session provider or split a consultation', async () => {
  const state = newState()
  const send = (text: string) => command(state,text,()=>{},new AbortController().signal,async () => ({text:'Blue'}))
  await send('/swarm on')
  await send('/consult --provider claude A || B')
  await send('/consult --provider opencode Question')
  assert.equal(state.provider,'flash')
  assert.equal(state.usage.claude.calls,1)
  assert.equal(state.usage.opencode.calls,1)
  await send('/provider claude')
  await send('one || two')
  assert.equal(state.usage.claude.calls,3)
  await assert.rejects(send('/consult --provider typo Question'))
  await send('/new')
  assert.deepEqual(state,newState())
})
