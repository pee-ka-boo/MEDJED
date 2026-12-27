<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/medjed-mark-white.svg">
    <img src="web/medjed-mark.svg" width="220" alt="MEDJED mark: a shrouded figure with two eyes and bare feet">
  </picture>
</p>

<h1 align="center">MEDJED</h1>

<p align="center"><strong>Split work when it helps. Check it before it counts.</strong><br>
A terminal harness for running dependent model calls with explicit limits and acceptance checks.</p>

<p align="center">
  <a href="https://github.com/pee-ka-boo/MEDJED/actions/workflows/pages.yml"><img src="https://github.com/pee-ka-boo/MEDJED/actions/workflows/pages.yml/badge.svg?branch=main" alt="Verify and publish"></a>
  <a href="package.json"><img src="https://img.shields.io/badge/Node.js-22.18%2B-3c873a" alt="Node.js 22.18+"></a>
  <a href="package.json"><img src="https://img.shields.io/badge/TypeScript-7.0.2-3178c6" alt="TypeScript 7.0.2"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--or--later-7a2e1f" alt="AGPL-3.0-or-later"></a>
  <a href="docs/RESEARCH.md"><img src="https://img.shields.io/badge/study-840_offline_batches-bf9e5c" alt="Study: 840 offline batches"></a>
</p>

<p align="center"><a href="https://pee-ka-boo.github.io/MEDJED/#study">Study</a> · <a href="docs/USAGE.md">Usage and CLI reference</a> · <a href="examples/review.json">Example plan</a> · <a href="docs/REFERENCES.md">Attribution</a></p>

## Why MEDJED

A release note needs a correct test count and a clear description of the change. Those can be prepared separately, but the final edit needs both. MEDJED makes that dependency explicit. If the count fails its check, the final edit is never sent.

```mermaid
flowchart LR
  A["sum<br/>must equal 5"] --> C["release<br/>combine both"]
  B["note<br/>draft one line"] --> C
```

## Quick start

Requires Linux and Node.js 22.18+. The demo needs no account, API key or npm install.

```sh
git clone https://github.com/pee-ka-boo/MEDJED.git
cd MEDJED
node src/cli.ts
```

MEDJED is written in strict TypeScript and runs directly on Node.js 22.18+ through native type stripping, so the demo and CLI need no build step or install. For development, `npm install` installs the pinned TypeScript 7.0.2 compiler and Node.js types (the only development dependencies; there are no runtime dependencies), and `npm run typecheck` checks the project.

Type `/demo 0`, then `/demo 80`. The first bundles four quick reads into one call. The second adds a simulated 80 ms wait per document and runs the reads in parallel; `/width 4` matches the benchmark's four workers. Ctrl+A shows recent jobs.

## What it does

- **Orders dependent work.** Missing or circular prerequisites are rejected before any call.
- **Stops failures from spreading.** Dependents are skipped while unrelated work continues.
- **Limits each batch.** Set concurrency, total calls and a deadline.
- **Reuses exact repeats.** Identical prompts with the same revision share one call within a batch.
- **Separates finished from checked.** `complete` means a full reply arrived. `verified` means it matched your expected text; it is `null` without a check and `false` when no answer arrived.

## Study

**Parallel work paid off when there was waiting to overlap.** We compared four parallel readers with one worker reading all four documents.

| Public replication, median | One bundle | Four parallel | Change |
| --- | ---: | ---: | ---: |
| No added wait, run 1 / run 2 | 165 / 163 ms | 180 / 173 ms | 9.2% / 5.9% slower |
| 80 ms per document, run 1 / run 2 | 484 / 485 ms | 258 / 256 ms | 46.8% / 47.3% faster |

Simulated workers on one small task: results measure coordination overhead, not model quality or production speed. An earlier implementation showed the same pattern; the two studies cover [840 offline batches](docs/RESEARCH.md) with raw data in [`web/data/`](web/data). Reproduce with `node bench/summary.ts web/data/*.json` and `node bench/run.ts --quick`.

## Live providers

Plain text, `ask` and `swarm` default to **DeepSeek Flash** (`DEEPSEEK_API_KEY`). For [English-only consultation](docs/CONSULTATION.md), `/consult` defaults to Codex. Use `/consult --provider claude` or `/consult --provider opencode` to select a different CLI for one question. Live calls send your prompt and any prerequisite replies to the selected provider and may cost money. Nothing is sent at startup, and MEDJED never switches providers automatically.

## Limits

- Checks are exact text matches after trimming. Prose still needs a reader.
- You choose how to split live work. MEDJED does not find the best split.
- MEDJED keeps session history in memory and does not retry. Provider CLIs can retry requests internally.

## Architecture and docs

- [Usage and CLI reference](docs/USAGE.md): commands, plan schema, result fields, exit codes, limits, pricing and CI.
- [Study and methods](docs/RESEARCH.md) and [references](docs/REFERENCES.md).
- Source map: `src/cli.ts` (CLI), `src/swarm.ts` (scheduler), `src/types.ts` (shared types), `src/ui/` (terminal), `src/` adapters and demo, `bench/` (runner), `web/` (site and data), `test/`.

## Contributing and license

Issues and pull requests welcome. Run `npm test` (or `node --test "test/**/*.test.ts"`) before submitting; for timing claims, include raw output from `bench/run.ts`.

Copyright (c) 2026 the medjed contributors. [AGPL-3.0-or-later](LICENSE) with the notice term in [NOTICE](NOTICE). The adapted terminal layout retains its [upstream MIT notice](licenses/dsh-TUI.txt).
