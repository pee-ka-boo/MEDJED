import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'
import { audit } from '../bench/summary.ts'

test('all 840 measured batches support the published comparison and acceptance controls', () => {
  for (const [i,key] of ['samples','repeat','public1','public2'].entries()) {
    const data = JSON.parse(readFileSync(new URL('../web/data/' + key + '.json', import.meta.url), 'utf8'))
    const rows = audit(data)
    assert.equal(rows.reduce((total, r) => total + r.n, 0),210)
    const split = rows.filter(row => row.key === 'four_width_four')
    assert.deepEqual(split.map(r => r.wins), [[6,21],[3,21],[3,21],[1,21]][i])
    assert.deepEqual(split.map(r => r.change), [
      ['7.3%','-48.4%'],['10.8%','-50.9%'],['9.2%','-46.8%'],['5.9%','-47.3%'],
    ][i])
  }
})

test('the static study table matches the default dataset and comparator', () => {
  const page = readFileSync(new URL('../web/index.html', import.meta.url), 'utf8')
  const data = JSON.parse(readFileSync(new URL('../web/data/samples.json', import.meta.url), 'utf8'))
  const arms = ['one_bundle', 'four_serial', 'four_width_two', 'four_width_four', 'eight_repeat_width_four']
  const labels = ['One bundle', 'Four serial calls', 'Four calls, width 2', 'Four calls, width 4', 'Eight calls, width 4']
  const timings = data.timings['80']
  const bundle = timings.one_bundle.median_ms
  const rows = [...page.matchAll(
    /<tr><th scope="row">([^<]+)<\/th><td class="bar-cell"><meter aria-hidden="true" value="([\d.]+)" min="0" max="800"><\/meter><\/td><td class="num">(\d+)<\/td><td class="delta">([^<]+)<\/td><\/tr>/g,
  )]
  assert.equal(rows.length, arms.length)
  rows.forEach(([, label, meter, ms, delta], index) => {
    const time = timings[arms[index]].median_ms
    assert.equal(label, labels[index])
    assert.equal(Number(meter), time)
    assert.equal(Number(ms), Math.round(time))
    if (index === 0) {
      assert.equal(delta, 'baseline')
    } else {
      const change = (time / bundle - 1) * 100
      assert.equal(delta, (change > 0 ? '+' : '−') + Math.abs(change).toFixed(1) + '%')
    }
  })
})

test('the website ships its assets and local targets', () => {
  const site = new URL('../web/',import.meta.url)
  const page = readFileSync(new URL('index.html',site),'utf8')
  for (const [,path] of page.matchAll(/(?:href|src|srcset)="([^"]+)"/g)) {
    if (path.startsWith('#')) assert(page.includes('id="' + path.slice(1)+'"'),path)
    else if (!path.startsWith('https://')) assert(existsSync(new URL(path,site)),path)
  }
})

test('the website architecture example matches the release-note plan', () => {
  const site = new URL('../web/', import.meta.url)
  const page = readFileSync(new URL('index.html', site), 'utf8')
  const plan = JSON.parse(readFileSync(new URL('../examples/review.json', import.meta.url), 'utf8'))
  const sum = plan.questions.find((question: { id?: string }) => question.id === 'sum')
  assert.ok(sum)
  assert.match(sum.prompt, /adds 7 tests and retires 2 tests/)
  assert.equal(sum.expect, '5')
  assert.match(page, /7 tests added, 2 retired/)
  assert.match(page, /Expected: 5/)
  assert.match(page, /7 − 2 = 5 · pass \/ fail/)
})

test('the website stays dark-only with canonical positioning and consultation contract', () => {
  const site = new URL('../web/', import.meta.url)
  const page = readFileSync(new URL('index.html', site), 'utf8')
  const css = readFileSync(new URL('styles.css', site), 'utf8')
  assert.match(page, /<meta name="color-scheme" content="dark">/)
  assert(!page.includes('prefers-color-scheme'))
  assert(!css.includes('prefers-color-scheme'))
  assert(page.includes('Terminal orchestrator for Swarm workflows and Super-agent-style delegation.'))
  assert.match(page, /no automatic fallback/)
  assert.match(page, /character filter, not a full language detector/)
  assert(!existsSync(new URL('favicon.svg', site)))
  assert.match(page, /Secondary development of <a href="https:\/\/github\.com\/ccch1mneyyy\/dsh-TUI">dsh-TUI<\/a>/)
  const readme = readFileSync(new URL('../README.md', import.meta.url), 'utf8')
  assert.match(readme, /Secondary development of <a href="https:\/\/github\.com\/ccch1mneyyy\/dsh-TUI">dsh-TUI<\/a>/)
})
