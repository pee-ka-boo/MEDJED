import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { checkCoverage, validate, verify } from './scan.mjs'

test('rejects a substituted scanner', () => assert.throws(() => verify(Buffer.from('fake')), /digest/))
test('requires a report for each input', () => {
  assert.throws(() => validate({}, ['go.mod']), /Invalid/)
  assert.throws(() => validate({ results: [] }, ['go.mod']), /Missing/)
})
test('retains advisories and package versions', () => {
  const row = { package: { name: 'sample', version: '1.0.0' } }
  const data = { results: [{ source: { path: 'pnpm-lock.yaml' }, packages: [row] }] }
  assert.deepEqual(validate(data, ['pnpm-lock.yaml']), [])
  row.vulnerabilities = [{}]
  assert.throws(() => validate(data, ['pnpm-lock.yaml']), /advisory ID/)
  row.vulnerabilities = [{ id: 'OSV-EXAMPLE' }]
  assert.deepEqual(validate(data, ['pnpm-lock.yaml']), [['pnpm-lock.yaml', 'sample', '1.0.0', 'OSV-EXAMPLE']])
})

test('repository dependency inputs match OSV coverage', () => {
  checkCoverage(resolve(import.meta.dirname, '../..'))
})

test('rejects missing, unreviewed and linked inputs without following dependencies', t => {
  const dir = mkdtempSync(join(tmpdir(), 'medjed-coverage-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  assert.throws(() => checkCoverage(dir), /Missing OSV inputs/)
  mkdirSync(join(dir, 'node_modules'))
  writeFileSync(join(dir, 'node_modules/yarn.lock'), '')
  assert.throws(() => checkCoverage(dir), /Missing OSV inputs/)
  mkdirSync(join(dir, 'new workspace'))
  writeFileSync(join(dir, 'new workspace/go.mod'), '')
  assert.throws(() => checkCoverage(dir), /Unreviewed OSV input new workspace\/go.mod/)
  rmSync(join(dir, 'new workspace/go.mod'))
  mkdirSync(join(dir, 'kernel'))
  symlinkSync('missing', join(dir, 'kernel/go.mod'))
  assert.throws(() => checkCoverage(dir), /regular OSV input/)
})
