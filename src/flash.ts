import { asRecord, type ParsedAnswer } from './types.ts'

// Inclusive MMDD ranges from the annual State Council notices.
// https://www.gov.cn/zhengce/content/202511/content_7047090.htm
// https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm
const holidays: Record<number, [number, number][]> = {
  2026: [[101, 103], [215, 223], [404, 406], [501, 505], [619, 621], [925, 927], [1001, 1007]],
  2027: [[101, 103], [205, 213], [403, 405], [501, 505], [609, 609], [915, 915], [1001, 1007]],
}

export interface FlashUsage {
  input: number
  output: number
  window?: 'peak' | 'idle'
  units?: number
  hit?: number
}

// Beijing time. Weekends stay off-peak even on make-up workdays.
// https://api-docs.deepseek.com/zh-cn/quick_start/pricing
export function windowAt(time: number): 'peak' | 'idle' | null {
  if (!Number.isFinite(time)) return null
  const date = new Date(time + 8 * 3600000)
  const hour = date.getUTCHours()
  if (!Number.isFinite(hour)) return null
  const day = (date.getUTCMonth() + 1) * 100 + date.getUTCDate()
  const holiday = holidays[date.getUTCFullYear()]?.some(([start, end]) => start <= day && day <= end)
  const weekday = date.getUTCDay() > 0 && date.getUTCDay() < 6
  return weekday && !holiday && ((hour >= 9 && hour < 12) || (hour >= 14 && hour < 18)) ? 'peak' : 'idle'
}

const count = (n: unknown): n is number => typeof n === 'number' && Number.isSafeInteger(n) && n >= 0
const MAX_RESPONSE_BYTES = 2_000_000
const LIMIT_ERROR = 'Flash response exceeds 2 MB'

async function readJson(response: Response): Promise<unknown> {
  const body = response.body
  if (!body) throw Error('Flash returned an invalid response')
  const declared = Number(response.headers.get('content-length'))
  if (Number.isFinite(declared) && declared > MAX_RESPONSE_BYTES) {
    await body.cancel().catch(() => {})
    throw Error(LIMIT_ERROR)
  }
  const reader = body.getReader()
  const chunks: Uint8Array[] = []
  let size = 0
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      if (!value) continue
      size += value.byteLength
      if (size > MAX_RESPONSE_BYTES) {
        await reader.cancel().catch(() => {})
        throw Error(LIMIT_ERROR)
      }
      chunks.push(value)
    }
  } finally {
    reader.releaseLock()
  }
  return JSON.parse(Buffer.concat(chunks).toString('utf8'))
}

export function flashUsage(data: unknown, at: number): FlashUsage | undefined {
  const row = asRecord(data)
  const input = row.prompt_tokens
  const output = row.completion_tokens
  if (!count(input) || !count(output)) return undefined
  const usage: FlashUsage = { input, output }
  const hit = row.prompt_cache_hit_tokens ?? asRecord(row.prompt_tokens_details).cached_tokens
  const miss = row.prompt_cache_miss_tokens ?? (typeof hit === 'number' ? input - hit : NaN)
  const window = windowAt(at)
  if (!count(hit) || !count(miss) || hit + miss !== input || !window) return usage
  // Use integer 10^-8 CNY units through aggregation. Cache hits are already part of prompt_tokens.
  const units = (2 * hit + 100 * miss + 400 * output) * (window === 'peak' ? 2 : 1)
  return Number.isSafeInteger(units) ? { ...usage, window, units, hit } : usage
}

export async function flash(prompt: string, signal: AbortSignal): Promise<ParsedAnswer> {
  const key = process.env.DEEPSEEK_API_KEY
  if (!key) throw Error('Flash needs DEEPSEEK_API_KEY. Use /demo for offline work.')
  let response: Response
  try {
    response = await fetch('https://api.deepseek.com/chat/completions', {
      method: 'POST', signal, redirect: 'error',
      headers: { Authorization: 'Bearer ' + key, 'Content-Type': 'application/json' },
      body: JSON.stringify({ model: 'deepseek-flash', messages: [{ role: 'user', content: prompt }],
        stream: false, max_tokens: 4096 }),
    })
  } catch {
    throw Error('Flash request failed')
  }
  if (!response.ok) {
    await response.body?.cancel().catch(() => {})
    throw Error('Flash response error (HTTP ' + response.status + ')')
  }
  let result: unknown
  try {
    result = await readJson(response)
  } catch (error) {
    if (error instanceof Error && error.message === LIMIT_ERROR) throw error
    throw Error('Flash returned an invalid response')
  }
  const row = asRecord(result)
  const usage = flashUsage(row.usage, Date.now())
  const choices = row.choices
  const answer = asRecord(Array.isArray(choices) ? choices[0] : undefined)
  const text = asRecord(answer.message).content
  const finishReason = answer.finish_reason
  if (!['stop','length'].some(reason => reason === finishReason) || typeof text !== 'string' || !text.trim()) {
    throw Object.assign(Error('Flash did not return a final answer'), { usage })
  }
  return { text: text.slice(0, 12000).replace(/[\uD800-\uDBFF]$/u, ''), truncated: text.length > 12000 || finishReason === 'length', usage }
}

export function money(units: number): string {
  return units === 0 ? '¥0' : '¥' + (units / 1e8).toFixed(8).replace(/0+$/, '').replace(/\.$/, '')
}
