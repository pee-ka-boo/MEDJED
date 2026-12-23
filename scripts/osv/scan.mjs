import { createHash } from 'node:crypto'
import { execFileSync, spawnSync } from 'node:child_process'
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, renameSync, rmSync, writeFileSync } from 'node:fs'
import { homedir, tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { pathToFileURL } from 'node:url'

const root = resolve(import.meta.dirname, '../..')
const cacheRoot = resolve(process.env.XDG_CACHE_HOME || join(homedir(), '.cache'), 'medjed-public')
const pin = JSON.parse(readFileSync(new URL('./osv-scanner.json', import.meta.url)))
const sha = bytes => createHash('sha256').update(bytes).digest('hex')
const inputs = ['egress/Cargo.lock', 'kernel/go.mod']

// Only the reviewed paths above may be submitted to the remote service.
// Surface new inputs locally before a scan can claim complete coverage.
const manifests = new Set([
  'pnpm-lock.yaml', 'package-lock.json', 'npm-shrinkwrap.json', 'yarn.lock',
  'bun.lock', 'bun.lockb', 'Cargo.lock', 'go.mod', 'poetry.lock', 'uv.lock',
  'requirements.txt', 'Pipfile.lock', 'composer.lock', 'Gemfile.lock',
])
export function checkCoverage(directory) {
  const missing = new Set(inputs)
  function walk(relative) {
    for (const entry of readdirSync(join(directory, relative), { withFileTypes: true })) {
      const file = join(relative, entry.name)
      if (manifests.has(entry.name)) {
        if (!missing.delete(file)) throw Error('Unreviewed OSV input ' + file)
        if (!entry.isFile()) throw Error('Expected regular OSV input ' + file)
      } else if (entry.isDirectory() && entry.name !== '.git' &&
        entry.name !== 'node_modules' && file !== 'egress/target') {
        walk(file)
      }
    }
  }
  walk('')
  if (missing.size) throw Error('Missing OSV inputs ' + [...missing].join(', '))
}

export function verify(bytes) {
  const digest = pin.sha256[process.platform + '-' + process.arch]
  if (!digest || sha(bytes) !== digest) throw Error('Unsupported platform or invalid OSV-Scanner digest')
}

function scanner(work) {
  const file = join(work, 'osv-scanner')
  const cache = join(cacheRoot, 'osv-scanner', pin.version, process.arch)
  const supplied = process.env.OSV_SCANNER_BIN
  if (supplied || existsSync(cache)) {
    writeFileSync(file, readFileSync(supplied || cache), { mode: 0o600 })
  } else {
    const arch = { x64: 'amd64', arm64: 'arm64' }[process.arch]
    if (!arch || process.platform !== 'linux') throw Error('Expected Linux x64 or arm64')
    const url = 'https://github.com/google/osv-scanner/releases/download/v' + pin.version + '/osv-scanner_linux_' + arch
    execFileSync('curl', ['-q', '-fsSL', '--proto', '=https', '--max-time', '120', '-o', file, url])
  }
  const bytes = readFileSync(file)
  verify(bytes)
  if (!existsSync(cache)) {
    mkdirSync(dirname(cache), { recursive: true })
    writeFileSync(cache, bytes, { mode: 0o600, flag: 'wx' })
  }
  chmodSync(file, 0o700)
  return file
}

export function validate(report, expected) {
  if (!Array.isArray(report?.results)) throw Error('Invalid OSV report')
  const findings = []
  for (const file of expected) {
    const rows = report.results.filter(r => r.source?.path === file).flatMap(r => r.packages)
    if (!rows.length) throw Error('Missing OSV results for ' + file)
    for (const row of rows) {
      if (!row?.package?.name || !row.package.version) throw Error('Missing package identity')
      for (const v of row.vulnerabilities ?? []) {
        if (typeof v?.id !== 'string' || !v.id.trim()) throw Error('Missing advisory ID')
        findings.push([file, row.package.name, row.package.version, v.id])
      }
    }
  }
  return findings
}

function scan() {
  const directory = realpathSync(process.argv[2] ?? root)
  const work = mkdtempSync(join(tmpdir(), 'medjed-osv-'))
  const report = join(cacheRoot, 'security/osv.json')
  const evidence = { date: new Date().toISOString(), version: pin.version, status: 'error', inputs: {} }
  try {
    checkCoverage(directory)
    const binary = scanner(work)
    const config = join(work, 'osv-scanner.toml')
    writeFileSync(config, '# No exclusions.\n')
    const output = join(work, 'results.json')
    const args = ['scan', 'source', '--config', config, '--no-resolve', '--all-packages', '--all-vulns', '--format', 'json', '--output-file', output]
    for (const file of inputs) {
      const source = join(directory, file)
      if (realpathSync(source) !== source) throw Error('Symlinked lockfile path ' + file)
      const bytes = readFileSync(source)
      if (!bytes.length) throw Error('Empty input ' + file)
      evidence.inputs[file] = sha(bytes)
      const target = join(work, file)
      mkdirSync(dirname(target), { recursive: true })
      writeFileSync(target, bytes)
      args.push('--lockfile', target)
    }
    const env = { HOME: work, PATH: '/usr/bin:/bin' }
    for (const key of ['HTTPS_PROXY','HTTP_PROXY','NO_PROXY','https_proxy','http_proxy','no_proxy','SSL_CERT_FILE','SSL_CERT_DIR']) {
      if (process.env[key]) env[key] = process.env[key]
    }
    const result = spawnSync(binary, args, { cwd: work, env, timeout: 300000, stdio: ['ignore', 'ignore', 'inherit'] })
    if (![0, 1].includes(result.status)) throw Error('OSV scan incomplete, exit ' + result.status)
    const data = JSON.parse(readFileSync(output, 'utf8'))
    evidence.packages = data.results.reduce((n, row) => n + row.packages.length, 0)
    const expected = inputs.filter(file => {
      if (!file.endsWith('go.mod')) return true
      // OSV omits the main module when no third-party modules are required.
      const text = readFileSync(join(work, file), 'utf8')
      if (!/^module medjed\.dev\/kernel\s+go \d+\.\d+(?:\.\d+)?\s*$/u.test(text)) return true
      evidence.go = 'standard library only'
      return data.results.some(row => row.source.path === join(work, file))
    })
    for (const result of data.results) {
      const file = inputs.find(name => join(work, name) === result.source?.path)
      if (!file) throw Error('Unexpected scanner source')
      result.source.path = file
    }
    evidence.findings = validate(data, expected)
    checkCoverage(directory)
    for (const file of inputs) if (sha(readFileSync(join(directory, file))) !== evidence.inputs[file]) throw Error('Lockfile changed during scan')
    evidence.status = result.status || evidence.findings.length ? 'findings' : 'pass'
    console.log('OSV', evidence.status, evidence.packages, 'packages,', evidence.findings.length, 'findings')
    if (evidence.status !== 'pass') process.exitCode = 1
  } finally {
    rmSync(work, { recursive: true, force: true })
    mkdirSync(dirname(report), { recursive: true })
    const temp = report + '.' + process.pid
    writeFileSync(temp, JSON.stringify(evidence, null, 2) + '\n', { mode: 0o600, flag: 'wx' })
    renameSync(temp, report)
  }
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try { scan() } catch (error) { console.error(error.message); process.exitCode = 2 }
}
