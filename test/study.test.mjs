import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'
import { audit } from '../bench/summary.mjs'

test('all 840 measured batches support the published comparison and acceptance controls', () => {
  for (const [i,key] of ['samples','repeat','public1','public2'].entries()) {
    const data = JSON.parse(readFileSync(new URL('../web/data/' + key + '.json', import.meta.url)))
    const rows = audit(data)
    assert.equal(rows.reduce((total, r) => total + r.n, 0),210)
    const split = rows.filter(row => row.key === 'four_width_four')
    assert.deepEqual(split.map(r => r.wins), [[6,21],[3,21],[3,21],[1,21]][i])
    assert.deepEqual(split.map(r => r.change), [
      ['7.3%','-48.4%'],['10.8%','-50.9%'],['9.2%','-46.8%'],['5.9%','-47.3%'],
    ][i])
  }
})

test('the website ships its assets and local targets', () => {
  const site = new URL('../web/',import.meta.url)
  const page = readFileSync(new URL('index.html',site),'utf8')
  for (const [,path] of page.matchAll(/(?:href|src|srcset)="([^"]+)"/g)) {
    if (path.startsWith('#')) assert(page.includes('id="' + path.slice(1)+'"'),path)
    else if (!path.startsWith('https://')) assert(existsSync(new URL(path,site)),path)
  }
})
