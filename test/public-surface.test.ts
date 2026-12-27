import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test, type TestContext } from 'node:test'
import { fileURLToPath } from 'node:url'
import {
  MAX_FILE_BYTES, scanFile, scanText, verifyPublicSurface,
} from '../scripts/verify-public-surface.ts'

const repoRoot = fileURLToPath(new URL('..', import.meta.url))
const gate = fileURLToPath(new URL('../scripts/verify-public-surface.ts', import.meta.url))

function tempRoot(t: TestContext, prefix: string): string {
  const root = mkdtempSync(join(tmpdir(), prefix))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  return root
}

function git(root: string, ...args: string[]): void {
  const result = spawnSync('git', args, { cwd: root, encoding: 'utf8', timeout: 30_000 })
  assert.ifError(result.error)
  assert.equal(result.status, 0, result.stderr)
}

test('private paths, identifiers, engagement data, secrets and internal notes are detected', () => {
  const leaks: Array<[string, string]> = [
    ['absolute-home-path-linux', '/ho' + 'me/someone/project/notes.txt'],
    ['absolute-home-path-macos', '/Us' + 'ers/someone/project/notes.txt'],
    ['absolute-home-path-windows', 'C:' + '\\' + 'Users\\someone\\project\\notes.txt'],
    ['private-repo-path', 'private/' + 'agent-' + 'design/notes.md'],
    ['private-experience-path', 'bootstrap/configs/' + 'medjed/experience/notes.md'],
    ['private-plugin-identifier-generator', 'dsh-infinite-' + 'gen-n'],
    ['private-plugin-identifier-groups', 'dsh-medjed-' + 'groups'],
    ['private-toolkit-kernel-path', 'toolkit/' + 'kernel'],
    ['internal-tool-identifier', 'medjed_' + 'exec'],
    ['engagement-identifier', 'range-' + 'lab/notes.txt'],
    ['private-ipv4', '10.' + '0.0.5'],
    ['secret-api-key', 'sk-' + 'Z'.repeat(24)],
    ['secret-aws-key', 'AKIA' + 'ABCDEFGHIJKLMNOP'],
    ['secret-github-token', 'ghp_' + 'A'.repeat(24)],
    ['secret-private-key', '-----BEGIN RSA ' + 'PRIVATE KEY-----'],
    ['secret-assignment', 'api' + '_key = "' + 'x'.repeat(24) + '"'],
    ['internal-note', 'internal-' + 'only note'],
  ]
  for (const [rule, text] of leaks) {
    const hits = scanText('fixture.txt', text)
    assert.ok(hits.some(hit => hit.rule === rule), `${rule}: ${JSON.stringify(hits)}`)
    assert.equal(hits.find(hit => hit.rule === rule)?.line, 1)
  }

  const secret = 'sk-' + 'Z'.repeat(24)
  const serialized = JSON.stringify(scanText('fixture.txt', secret))
  assert.ok(!serialized.includes(secret))
  assert.ok(!serialized.includes('ZZZZZZZZ'))
})

test('public project names and environment variable references stay clean', () => {
  for (const text of [
    'OpenCode remains an optional adapter. OpenAI Agents SDK and Claude Code are public references.',
    'dsh-TUI, dsh-std, dsh-ui-whale, dsh-anchored-standard and dsh-superagent-prototype',
    'DEEPSEEK_API_KEY and ANTHROPIC_API_KEY are read from the environment.',
    "MEDJED's pentest toolkit and pentest evidence workflow are design notes.",
    'See https://github.com/pee-ka-boo/MEDJED/blob/main/docs/REFERENCES.md',
    'node bench/run.ts --quick',
    'TypeScript 7.0.2, sk-short, 10.0.0',
  ]) assert.deepEqual(scanText('clean.txt', text), [], text)
})

test('file policy rejects large, binary and source-map files but allows the public image', t => {
  const root = tempRoot(t, 'medjed-surface-')
  mkdirSync(join(root, 'web'), { recursive: true })
  writeFileSync(join(root, 'web/og-image.png'), Buffer.from([0x89, 0x50, 0x4e, 0x47, 0, 0]))
  writeFileSync(join(root, 'blob.bin'), Buffer.from([0, 1, 2, 3]))
  writeFileSync(join(root, 'big.txt'), 'a'.repeat(MAX_FILE_BYTES + 1))
  writeFileSync(join(root, 'bundle.js.map'), '{}')
  writeFileSync(join(root, '.env'), 'MODE=test\n')

  assert.equal(scanFile(root, 'web/og-image.png').some(hit => hit.rule === 'unexpected-binary-file'), false)
  assert.ok(scanFile(root, 'blob.bin').some(hit => hit.rule === 'unexpected-binary-file'))
  assert.ok(scanFile(root, 'big.txt').some(hit => hit.rule === 'large-file'))
  assert.ok(scanFile(root, 'bundle.js.map').some(hit => hit.rule === 'source-map-file'))
  assert.ok(scanFile(root, '.env').some(hit => hit.rule === 'secret-file-name'))
  assert.ok(scanFile(root, '../outside.txt').some(hit => hit.rule === 'unsafe-path'))
})

test('the CLI gate fails closed on fixture leaks and passes the public repository', t => {
  const root = tempRoot(t, 'medjed-gate-')
  git(root, 'init', '-q')
  writeFileSync(join(root, 'package.json'), JSON.stringify({
    name: 'surface-fixture', version: '1.0.0', private: true,
  }))
  writeFileSync(join(root, 'notes.txt'), 'OpenCode and OpenAI are public names.\n')
  git(root, 'add', 'package.json', 'notes.txt')

  const clean = spawnSync(process.execPath, [gate], { cwd: root, encoding: 'utf8', timeout: 60_000 })
  assert.ifError(clean.error)
  assert.equal(clean.status, 0, clean.stderr)
  assert.match(clean.stdout, /public surface verification passed/)

  const secret = 'sk-' + 'Q'.repeat(24)
  writeFileSync(join(root, 'leak.txt'), `token ${secret}\n`)
  git(root, 'add', 'leak.txt')
  const failed = spawnSync(process.execPath, [gate], { cwd: root, encoding: 'utf8', timeout: 60_000 })
  assert.ifError(failed.error)
  assert.equal(failed.status, 1)
  assert.match(failed.stderr, /secret-api-key/)
  assert.ok(!(failed.stdout + failed.stderr).includes(secret))
  assert.ok(!(failed.stdout + failed.stderr).includes('QQQQQQQQ'))

  const report = verifyPublicSurface(repoRoot)
  assert.deepEqual(report.violations, [])
  assert.ok(report.checkedCount >= report.trackedCount)
})

test('the gate fails closed when the package surface cannot be determined', t => {
  const root = tempRoot(t, 'medjed-gate-error-')
  git(root, 'init', '-q')
  writeFileSync(join(root, 'notes.txt'), 'public notes\n')
  git(root, 'add', 'notes.txt')
  const result = spawnSync(process.execPath, [gate], { cwd: root, encoding: 'utf8', timeout: 60_000 })
  assert.ifError(result.error)
  assert.equal(result.status, 1)
  assert.match(result.stderr, /public surface verification failed/)
})
