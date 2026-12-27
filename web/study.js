'use strict'

const controls = document.querySelector('#controls')
const fieldsets = [...controls.querySelectorAll('fieldset')]
const bars = document.querySelector('#bars')
const rows = [...bars.querySelectorAll('tr')]
const arms = ['one_bundle', 'four_serial', 'four_width_two', 'four_width_four', 'eight_repeat_width_four']
const datasets = {
  original1: 'data/samples.json', original2: 'data/repeat.json',
  public1: 'data/public1.json', public2: 'data/public2.json',
}
const values = new Map()
const MINUS = '\u2212'

function formatDelta(time, bundle) {
  const change = (time / bundle - 1) * 100
  if (Math.abs(change) < 0.05) return 'baseline'
  return (change > 0 ? '+' : MINUS) + Math.abs(change).toFixed(1) + '%'
}

function draw() {
  const { study, run, delay, metric } = Object.fromEntries(new FormData(controls))
  const path = datasets[study + run]
  const timings = values.get(path).timings[delay]
  const bundle = timings.one_bundle
  const parallel = timings.four_width_four
  const duplicate = timings.eight_repeat_width_four
  const change = (parallel[metric] / bundle[metric] - 1) * 100
  const repeat = (duplicate[metric] / parallel[metric] - 1) * 100
  const wins = parallel.samples_ms.filter((time, index) => time < bundle.samples_ms[index]).length
  const n = parallel.samples_ms.length
  const label = metric === 'median_ms' ? 'Median' : 'P95'
  const name = study === 'original' ? 'Original study' : 'Public replication'
  document.querySelector('#caption').textContent = [name, 'Run ' + run, delay + ' ms wait', label].join(' · ')
  bars.style.setProperty('--bundle', bundle[metric])
  rows.forEach((row, i) => {
    const time = timings[arms[i]][metric]
    row.querySelector('meter').value = time
    row.querySelector('.num').textContent = Math.round(time)
    row.querySelector('.delta').textContent = i === 0 ? 'baseline' : formatDelta(time, bundle[metric])
  })
  document.querySelector('#change').textContent =
    Math.abs(change).toFixed(1) + (change < 0 ? '% less time' : '% more time')
  document.querySelector('#outcome').textContent =
    (delay === '80' ? 'The four waits can overlap. ' : 'There is no added wait to overlap. ') +
    'Four workers beat one bundle in ' + wins + ' of ' + n + ' paired rounds.'
  document.querySelector('#duplicate').textContent = 'Repeating all four reads added ' +
    repeat.toFixed(1) + '% to the ' + (metric === 'median_ms' ? 'median' : 'P95') + ' time with zero new facts.'
  document.querySelector('#source').textContent = study === 'original'
    ? 'Original harness · Python fixture' : 'Public harness · Node.js fixture'
  document.querySelector('#data').href = path
}

// Fetch once so keyboard changes never race a slow network response.
Promise.all(Object.values(datasets).map(async path => {
  const response = await fetch(path)
  if (!response.ok) throw Error('Dataset unavailable')
  values.set(path, await response.json())
})).then(() => {
  fieldsets.forEach(set => { set.disabled = false })
  draw()
  controls.addEventListener('change', draw)
}).catch(() => { document.querySelector('#load-error').hidden = false })
