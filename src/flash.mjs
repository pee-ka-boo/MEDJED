// Inclusive MMDD ranges from the annual State Council notices.
// https://www.gov.cn/zhengce/content/202511/content_7047090.htm
// https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm
const holidays = {
  2026: [[101, 103], [215, 223], [404, 406], [501, 505], [619, 621], [925, 927], [1001, 1007]],
  2027: [[101, 103], [205, 213], [403, 405], [501, 505], [609, 609], [915, 915], [1001, 1007]],
}

// Beijing time. Weekends stay off-peak even on make-up workdays.
// https://api-docs.deepseek.com/zh-cn/quick_start/pricing
export function windowAt(time) {
  if (!Number.isFinite(time)) return null
  const date = new Date(time + 8 * 3600000)
  const hour = date.getUTCHours()
  if (!Number.isFinite(hour)) return null
  const day = (date.getUTCMonth() + 1) * 100 + date.getUTCDate()
  const holiday = holidays[date.getUTCFullYear()]?.some(([start, end]) => start <= day && day <= end)
  const weekday = date.getUTCDay() > 0 && date.getUTCDay() < 6
  return weekday && !holiday && ((hour >= 9 && hour < 12) || (hour >= 14 && hour < 18)) ? 'peak' : 'idle'
}

const count = n => Number.isSafeInteger(n) && n >= 0

export function flashUsage(data, at) {
  const input = data?.prompt_tokens
  const output = data?.completion_tokens
  if (!count(input) || !count(output)) return undefined
  const usage = { input, output }
  const hit = data.prompt_cache_hit_tokens ?? data.prompt_tokens_details?.cached_tokens
  const miss = data.prompt_cache_miss_tokens ?? input - hit
  const window = windowAt(at)
  if (!count(hit) || !count(miss) || hit + miss !== input || !window) return usage
  // Use integer 10^-8 CNY units through aggregation. Cache hits are already part of prompt_tokens.
  const units = (2 * hit + 100 * miss + 400 * output) * (window === 'peak' ? 2 : 1)
  return Number.isSafeInteger(units) ? { ...usage, window, units, hit } : usage
}

export async function flash(prompt, signal) {
  const key = process.env.DEEPSEEK_API_KEY
  if (!key) throw Error('Flash needs DEEPSEEK_API_KEY. Use /demo for offline work.')
  let response, result
  try {
    response = await fetch('https://api.deepseek.com/chat/completions', {
      method: 'POST', signal, redirect: 'error',
      headers: { Authorization: 'Bearer ' + key, 'Content-Type': 'application/json' },
      body: JSON.stringify({ model: 'deepseek-flash', messages: [{ role: 'user', content: prompt }],
        stream: false, max_tokens: 4096 }),
    })
    if (!response.ok) {
      await response.body?.cancel()
      throw Error()
    }
    result = await response.json()
  } catch {
    throw Error(response?.status ? 'Flash response error (HTTP ' + response.status + ')' : 'Flash request failed')
  }
  const usage = flashUsage(result?.usage, Date.now())
  const answer = result?.choices?.[0]
  const text = answer?.message?.content
  if (!['stop','length'].includes(answer?.finish_reason) || typeof text !== 'string' || !text.trim()) {
    throw Object.assign(Error('Flash did not return a final answer'), { usage })
  }
  return { text: text.slice(0, 12000).replace(/[\uD800-\uDBFF]$/u, ''), truncated: text.length > 12000 || answer.finish_reason === 'length', usage }
}

export function money(units) {
  return units === 0 ? '¥0' : '¥' + (units / 1e8).toFixed(8).replace(/0+$/, '').replace(/\.$/, '')
}
