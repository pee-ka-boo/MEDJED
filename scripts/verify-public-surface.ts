import { spawnSync } from 'node:child_process'
import { lstatSync, readFileSync, realpathSync } from 'node:fs'
import { isAbsolute, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export type Category =
  'private-path' | 'private-identifier' | 'engagement' | 'secret' | 'internal-note' | 'file-policy'

export interface Violation {
  path: string
  line: number
  rule: string
  category: Category
  sources: string[]
}

export interface SurfaceReport {
  root: string
  trackedCount: number
  packageCount: number
  checkedCount: number
  violations: Violation[]
}

interface PatternRule {
  id: string
  category: Category
  pattern: RegExp
}

const reg = (source: string, flags = ''): RegExp => new RegExp(source, flags)

// Keep rule sources split where a literal would otherwise match this file.
const CONTENT_RULES: readonly PatternRule[] = [
  { id: 'absolute-home-path-linux', category: 'private-path', pattern: /\/home\/[A-Za-z0-9._-]+/ },
  { id: 'absolute-home-path-macos', category: 'private-path', pattern: /\/Users\/[A-Za-z0-9._-]+/ },
  { id: 'absolute-home-path-windows', category: 'private-path', pattern: /[A-Za-z]:\\Users\\[A-Za-z0-9._-]+/ },
  {
    id: 'private-repo-path', category: 'private-path',
    pattern: reg('private[\\\\/]+agent-' + 'design'),
  },
  {
    id: 'private-experience-path', category: 'private-path',
    pattern: reg('bootstrap[\\\\/]+configs[\\\\/]+' + 'medjed[\\\\/]+experience'),
  },
  {
    id: 'private-plugin-identifier-generator', category: 'private-identifier',
    pattern: reg('dsh-infinite-' + 'gen-n'),
  },
  {
    id: 'private-plugin-identifier-groups', category: 'private-identifier',
    pattern: reg('dsh-medjed-' + 'groups'),
  },
  {
    id: 'private-toolkit-kernel-path', category: 'private-identifier',
    pattern: reg('toolkit[\\\\/]+kernel'),
  },
  {
    id: 'internal-tool-identifier', category: 'private-identifier',
    pattern: reg('medjed_(?:check|exec|ledger_verify|claim_add|claim_report|intel)'),
  },
  {
    id: 'engagement-identifier', category: 'engagement',
    pattern: reg(
      '\\b(?:range-' + 'lab|dst-' + 'pentest)\\b' +
      '|\\bengagement(?:[_-](?:id|name|data|notes?|file)|Id|ID)\\b' +
      '|(?:^|[\\\\/])engagements?[\\\\/]',
    ),
  },
  {
    id: 'private-ipv4', category: 'engagement',
    pattern: /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/,
  },
  { id: 'secret-api-key', category: 'secret', pattern: /\bsk-[A-Za-z0-9_-]{16,}/ },
  { id: 'secret-aws-key', category: 'secret', pattern: /\b(?:AKIA|ASIA)[0-9A-Z]{16}\b/ },
  { id: 'secret-github-token', category: 'secret', pattern: /\bgh[pousr]_[A-Za-z0-9]{20,}\b/ },
  { id: 'secret-github-pat', category: 'secret', pattern: /\bgithub_pat_[A-Za-z0-9_]{20,}\b/ },
  { id: 'secret-slack-token', category: 'secret', pattern: /\bxox[baprs]-[A-Za-z0-9-]{10,}\b/ },
  { id: 'secret-google-api-key', category: 'secret', pattern: /\bAIza[0-9A-Za-z_-]{35}\b/ },
  { id: 'secret-npm-token', category: 'secret', pattern: /\bnpm_[A-Za-z0-9]{30,}\b/ },
  {
    id: 'secret-private-key', category: 'secret',
    pattern: reg('-----BEGIN [A-Z0-9 ]*' + 'PRIVATE KEY-----'),
  },
  {
    id: 'secret-assignment', category: 'secret',
    pattern: /["']?(?:api[_-]?key|secret|password|passwd|access[_-]?token|auth[_-]?token|client[_-]?secret)["']?\s*[:=]\s*["'][A-Za-z0-9_./+=-]{16,}["']/i,
  },
  {
    id: 'secret-bearer-token', category: 'secret',
    pattern: /Authorization\s*:\s*Bearer\s+[A-Za-z0-9._~+/-]{20,}=*/i,
  },
  { id: 'secret-url-credentials', category: 'secret', pattern: /https?:\/\/[^/\s:@]+:[^/\s@]+@/i },
  {
    id: 'internal-note', category: 'internal-note',
    pattern: reg('\\b(?:internal[- ]only|do not ' + 'publish|do not ' + 'commit)\\b', 'i'),
  },
]

const PATH_RULES: readonly PatternRule[] = [
  { id: 'source-map-file', category: 'file-policy', pattern: /\.map$/i },
  { id: 'node-modules-path', category: 'file-policy', pattern: /(^|\/)node_modules(\/|$)/ },
  {
    id: 'secret-file-name', category: 'file-policy',
    pattern: /(^|\/)(?:\.env(?:\.[^/]*)?|\.npmrc|\.pypirc|id_rsa|id_ed25519|\.ssh\/)/i,
  },
  { id: 'secret-file-extension', category: 'file-policy', pattern: /\.(?:pem|key|p12|pfx|jks)$/i },
]

export const MAX_FILE_BYTES = 256 * 1024
export const BINARY_ALLOWLIST: Readonly<Record<string, number>> = {
  'web/og-image.png': 128 * 1024,
}

const make = (path: string, line: number, rule: PatternRule, sources: readonly string[]): Violation => ({
  path, line, rule: rule.id, category: rule.category, sources: [...sources],
})

export function scanPath(path: string, sources: readonly string[] = []): Violation[] {
  const hits: Violation[] = []
  for (const rule of PATH_RULES) if (rule.pattern.test(path)) hits.push(make(path, 0, rule, sources))
  for (const rule of CONTENT_RULES) if (rule.pattern.test(path)) hits.push(make(path, 0, rule, sources))
  return hits
}

export function scanText(path: string, text: string, sources: readonly string[] = []): Violation[] {
  const hits: Violation[] = []
  const lines = text.split(/\r\n|\r|\n/)
  for (let index = 0; index < lines.length; index++) {
    for (const rule of CONTENT_RULES) {
      if (rule.pattern.test(lines[index])) hits.push(make(path, index + 1, rule, sources))
    }
  }
  return hits
}

export function scanFile(root: string, path: string, sources: readonly string[] = []): Violation[] {
  const hits = scanPath(path, sources)
  const normalized = path.replaceAll('\\', '/')
  if (!path || normalized.startsWith('/') || /^[A-Za-z]:\//.test(normalized)
    || normalized.split('/').includes('..')) {
    hits.push({
      path, line: 0, rule: 'unsafe-path', category: 'file-policy', sources: [...sources],
    })
    return hits
  }
  const absolute = resolve(root, path)
  const rel = relative(root, absolute)
  if (!rel || rel.startsWith('..') || isAbsolute(rel)) {
    hits.push({
      path, line: 0, rule: 'outside-root', category: 'file-policy', sources: [...sources],
    })
    return hits
  }
  let stat
  try {
    stat = lstatSync(absolute)
  } catch {
    hits.push({
      path, line: 0, rule: 'missing-file', category: 'file-policy', sources: [...sources],
    })
    return hits
  }
  if (!stat.isFile()) {
    hits.push({
      path, line: 0, rule: 'non-regular-file', category: 'file-policy', sources: [...sources],
    })
    return hits
  }
  if (stat.size > MAX_FILE_BYTES) {
    hits.push({
      path, line: 0, rule: 'large-file', category: 'file-policy', sources: [...sources],
    })
    return hits
  }
  const binaryLimit = BINARY_ALLOWLIST[path]
  if (binaryLimit !== undefined && stat.size > binaryLimit) {
    hits.push({
      path, line: 0, rule: 'large-binary-file', category: 'file-policy', sources: [...sources],
    })
    return hits
  }

  const bytes = readFileSync(absolute)
  const binary = bytes.includes(0)
  if (binary && binaryLimit === undefined) {
    hits.push({
      path, line: 0, rule: 'unexpected-binary-file', category: 'file-policy', sources: [...sources],
    })
  }
  let text: string
  if (binary) {
    text = bytes.toString('latin1')
  } else {
    try {
      text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
    } catch {
      hits.push({
        path, line: 0, rule: 'non-utf8-text', category: 'file-policy', sources: [...sources],
      })
      text = bytes.toString('latin1')
    }
  }
  hits.push(...scanText(path, text, sources))
  return hits
}

export function collectTrackedFiles(root: string): string[] {
  const result = spawnSync('git', ['-C', root, 'ls-files', '-z'], {
    encoding: 'utf8', timeout: 30_000, maxBuffer: 32 * 1024 * 1024,
  })
  if (result.error) throw Error('git ls-files failed: ' + result.error.message)
  if (result.status !== 0) {
    throw Error('git ls-files failed: ' + ((result.stderr || '').trim().split('\n').slice(-3).join(' ') || `exit ${result.status}`))
  }
  const files = result.stdout.split('\0').filter(Boolean)
  if (!files.length) throw Error('git ls-files returned no tracked files')
  return files
}

export function collectPackFiles(root: string): string[] {
  const result = spawnSync('npm', ['pack', '--dry-run', '--json', '--ignore-scripts'], {
    cwd: root,
    encoding: 'utf8',
    timeout: 60_000,
    maxBuffer: 16 * 1024 * 1024,
    env: { ...process.env, npm_config_loglevel: 'error', npm_config_update_notifier: 'false' },
  })
  if (result.error) throw Error('npm pack --dry-run failed: ' + result.error.message)
  if (result.status !== 0) {
    throw Error('npm pack --dry-run failed: ' + ((result.stderr || '').trim().split('\n').slice(-3).join(' ') || `exit ${result.status}`))
  }
  let data: unknown
  try {
    data = JSON.parse(result.stdout)
  } catch {
    throw Error('npm pack --dry-run did not return JSON')
  }
  if (!Array.isArray(data) || data.length !== 1) {
    throw Error('npm pack --dry-run returned unexpected JSON')
  }
  const entry = data[0] as { files?: unknown }
  if (!Array.isArray(entry?.files) || !entry.files.length) {
    throw Error('npm pack --dry-run returned no file list')
  }
  return entry.files.map((item: unknown) => {
    if (!item || typeof item !== 'object' || typeof (item as { path?: unknown }).path !== 'string') {
      throw Error('npm pack --dry-run returned an invalid file entry')
    }
    return (item as { path: string }).path
  })
}

export function verifyPublicSurface(root: string): SurfaceReport {
  const absoluteRoot = resolve(root)
  const tracked = collectTrackedFiles(absoluteRoot)
  const packaged = collectPackFiles(absoluteRoot)
  const files = new Map<string, Set<string>>()
  for (const file of tracked) {
    const sources = files.get(file) ?? new Set<string>()
    sources.add('tracked')
    files.set(file, sources)
  }
  for (const file of packaged) {
    const sources = files.get(file) ?? new Set<string>()
    sources.add('package')
    files.set(file, sources)
  }
  const violations: Violation[] = []
  for (const [file, sourceSet] of [...files].sort(([a], [b]) => a.localeCompare(b))) {
    const sources = [...sourceSet].sort()
    violations.push(...scanFile(absoluteRoot, file, sources))
  }
  return {
    root: absoluteRoot,
    trackedCount: tracked.length,
    packageCount: packaged.length,
    checkedCount: files.size,
    violations,
  }
}

function isMain(): boolean {
  if (!process.argv[1]) return false
  try {
    return realpathSync(resolve(process.argv[1])) === realpathSync(fileURLToPath(import.meta.url))
  } catch {
    return false
  }
}

function main(): number {
  try {
    const report = verifyPublicSurface(process.cwd())
    if (report.violations.length) {
      console.error(`public surface verification failed: ${report.violations.length} violation(s)`)
      for (const violation of report.violations) {
        const where = violation.line > 0 ? `${violation.path}:${violation.line}` : violation.path
        const sources = violation.sources.length ? ` [${violation.sources.join(',')}]` : ''
        console.error(`- ${where} ${violation.rule} (${violation.category})${sources}`)
      }
      return 1
    }
    console.log(
      `public surface verification passed: ${report.checkedCount} files checked ` +
      `(${report.trackedCount} tracked, ${report.packageCount} packaged)`,
    )
    return 0
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    console.error('public surface verification failed: ' + message)
    return 1
  }
}

if (isMain()) process.exitCode = main()
