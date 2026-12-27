<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/medjed-mark-white.svg">
    <img src="web/medjed-mark.svg" width="220" alt="MEDJED mark: a shrouded figure with two eyes and bare feet">
  </picture>
</p>

<h1 align="center">MEDJED</h1>

<p align="center"><strong>Split work when it helps. Check it before it counts.</strong><br>
Terminal orchestrator for Swarm workflows and Super-agent-style delegation.</p>

<p align="center"><strong>Secondary development of <a href="https://github.com/ccch1mneyyy/dsh-TUI">dsh-TUI</a></strong><br>
by chimney. The terminal layout and wordmark geometry are adapted under its MIT license; the scheduler, CLI, provider adapters, study and website are MEDJED's own.</p>

<p align="center">
  <a href="https://github.com/pee-ka-boo/MEDJED/actions/workflows/pages.yml"><img src="https://github.com/pee-ka-boo/MEDJED/actions/workflows/pages.yml/badge.svg?branch=main" alt="Verify and publish"></a>
  <a href="package.json"><img src="https://img.shields.io/badge/Node.js-22.18%2B-3c873a" alt="Node.js 22.18+"></a>
  <a href="package.json"><img src="https://img.shields.io/badge/TypeScript-7.0.2-3178c6" alt="TypeScript 7.0.2"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--or--later-7a2e1f" alt="AGPL-3.0-or-later"></a>
</p>

<p align="center"><a href="#how-swarm-works">How it works</a> · <a href="#design-background">Design background</a> · <a href="#consultation">Consultation</a> · <a href="#quick-start">Quick start</a> · <a href="#study">Offline study</a> · <a href="docs/USAGE.md">Usage and CLI reference</a></p>

## Why MEDJED

MEDJED runs a caller-defined plan of model calls as a bounded Swarm. You define the questions, dependencies, expected answers and limits; MEDJED validates the plan, schedules ready tasks, stops dependent work when a prerequisite fails, and reports what completed, what matched its expected answer and what usage is known. Optional Codex or Claude Code consultation is read-only, requests English and stays outside the Swarm. The caller owns task definition, answer review and final delivery.

## How Swarm works

```mermaid
flowchart LR
  P["<b>1 · Plan</b><br/>questions, dependencies,<br/>expected answers"]
  subgraph B["Your limits: concurrency · calls · deadline"]
    direction LR
    R1["<b>2 · Run</b><br/>required work"]
    R2["<b>2 · Run</b><br/>required work"]
    O["Optional work<br/>spare capacity only"]
    C{"<b>3 · Check</b>"}
    F["<b>4 · Combine</b><br/>needs both inputs"]
    S["Skipped<br/>never sent"]
  end
  D["<b>5 · Decide</b><br/>you sign off"]
  P --> R1 & R2
  P -.-> O
  R1 & R2 --> C
  C -->|pass| F --> D
  C -->|fail| S
  O -.-> D
  classDef base fill:#fbfaf7,stroke:#b08d4f,color:#171614
  classDef key fill:#345CAD,stroke:#345CAD,color:#ffffff
  classDef quiet fill:#f3f0e9,stroke:#7a766e,color:#5d5a54,stroke-dasharray:4 3
  class P,R1,R2,F,D base
  class C key
  class O,S quiet
```

Solid lines are required work. Dashed lines are optional and are cancelled when required work settles. A reply without an expected answer can continue, but stays marked unverified.

- **Orders dependent work.** Missing or cyclic prerequisites are rejected before any call. A failed prerequisite skips its dependents while unrelated work continues.
- **Keeps optional work optional.** Required tasks fill open slots first; optional branches use spare capacity without reserving required calls, and are cancelled when required work settles. A running optional branch can still delay a newly ready required task until a slot frees.
- **Enforces limits.** Concurrency 1–8, call budget 1–32 and a shared deadline; the scheduler aborts at the deadline and ignores late results, though synchronously blocked workers can delay enforcement. CLI commands accept `--concurrency`, `--max-calls` and `--timeout`; the terminal UI exposes `/width` for concurrency.
- **Reuses exact repeats.** Identical rendered prompts (including prerequisite replies) with the same revision share one answer within a batch, including in-flight work; each consumer applies its own check and reuse spends no call.
- **Separates finished from checked.** `complete` means a full reply arrived. `verified` means it matched your expected text. Required rows decide batch `ok`, `complete` and `verified`.
- **Accounts for calls.** Calls, reuse and token/price coverage stay visible; missing usage is never counted as zero. CLI JSON also reports peak concurrency.

A concrete two-branch release-note plan is in [`examples/review.json`](examples/review.json).

## Design background

MEDJED is an independent project. The works below provide context, not validation: their experiments were not reproduced here, and only MEDJED's tests, demo and recorded study describe its behaviour. [References](docs/REFERENCES.md) records source types, links and scope notes.

| Source | Relationship | What it means here |
| --- | --- | --- |
| [Super-agent design article](https://mp.weixin.qq.com/s/zoS7GlReWPhfCjENGxXCdg) and [`dsh-superagent-prototype`](https://github.com/deepseek-ai/dsh-superagent-prototype) | Design context | MEDJED adapts a narrower terminal subset: caller-owned plans, explicit limits, expected-answer checks, optional read-only consultation and caller review. The prototype's event Sources, Tickets, transactional outbox and autonomous workflows are not implemented. |
| [Anthropic: Building effective agents](https://www.anthropic.com/research/building-effective-agents), [OpenAI Agents SDK](https://openai.github.io/openai-agents-python/running_agents/) and [Scaling agent systems](https://arxiv.org/abs/2512.08296) | Engineering and research context | Workflow patterns, bounded loops, caller authority and coordination overhead inform the design. Their reported results are not evidence for MEDJED. |
| [DeepSeek-R1](https://arxiv.org/abs/2501.12948), [DeepSeek-Prover-V2](https://arxiv.org/abs/2504.21801) and [DeepSeekMath-V2](https://arxiv.org/abs/2511.22570) | Related reading | Studies of reasoning and machine-checked verification. MEDJED's `expect` checks compare text after trimming; they are not learned verification or formal proof. |
| [Multiagent debate](https://arxiv.org/abs/2305.14325) and [Why Do Multi-Agent LLM Systems Fail?](https://arxiv.org/abs/2503.13657) | Related reading | Motivation for keeping consultation optional, read-only and advisory. MEDJED implements no debate, voting or consensus mechanism. |

MEDJED is not affiliated with or endorsed by DeepSeek, Google, Anthropic or OpenAI.

## Consultation

One question, one reviewer, your decision.

| | Codex · default | Claude · by choice |
| --- | --- | --- |
| **Ask about** | Heavy technical work: implementation, debugging, code analysis, test strategy | Genuinely difficult reasoning, architecture, UX/visual or business judgment |
| **When** | Default for technical work, however large | When the question needs that judgment, or a consequential uncertainty remains after Codex; check current provider pricing |
| **Command** | `/consult QUESTION` | `/consult --provider claude QUESTION` |

Consultation requests English and rejects characters outside a supported set; that is a character check, not a full language detector. Codex is the default for heavy technical work; Claude is optional when the question needs difficult reasoning, architecture, UX or business judgment, or a consequential uncertainty remains after Codex. MEDJED does not price Codex or Claude calls; check current provider billing and keep briefs compact. One provider serves each batch, with no automatic fallback. See the [consultation contract](docs/CONSULTATION.md).

## Quick start

Requires Linux and Node.js 22.18+. The demo needs no account, API key or npm install.

```sh
git clone https://github.com/pee-ka-boo/MEDJED.git
cd MEDJED
node src/cli.ts
```

The project is written in strict TypeScript and runs directly on Node.js 22.18+ through native type stripping, with no build step or runtime dependencies.

Type `/demo 0`, then `/demo 80`. The first bundles four quick reads into one call. The second adds a simulated 80 ms wait per document and runs the reads in parallel; `/width 4` matches the benchmark's four workers. Ctrl+A shows recent jobs.

## Study

**In a small offline scheduling study, parallel work paid off when there was waiting to overlap.** We compared four parallel readers with one bundled call reading all four documents.

| Public replication, median | One bundle | Four parallel (width 4) | Elapsed change |
| --- | ---: | ---: | ---: |
| No added wait, run 1 / run 2 | 165 / 163 ms | 180 / 173 ms | 9.2% / 5.9% more time |
| 80 ms per document, run 1 / run 2 | 484 / 485 ms | 258 / 256 ms | 46.8% / 47.3% less time |

These are synthetic scheduling timings from a four-document fixture on one host, not model quality, provider cost or production speed. The published datasets predate the TypeScript migration; `bench/run.ts --quick` measures one round after warm-up, while a full run uses 21 rounds. See the [study and methods](docs/RESEARCH.md) and raw data in [`web/data/`](web/data). Reproduce with `node bench/summary.ts web/data/*.json` and `node bench/run.ts --quick`.

## Limits

- `expect` checks compare exact text after trimming. They do not establish factual accuracy or reasoning quality; prose still needs a reader.
- Optional branches are best-effort; only required rows decide the batch result.
- You choose how to split live work and set concurrency; MEDJED does not find the best split or auto-tune width.
- Optional branches use spare slots and are cancelled when required work settles; an optional branch already running can still delay a newly ready required task.
- MEDJED keeps session history in memory and does not retry. Provider CLIs can retry requests internally.
- Live calls send your prompt and any prerequisite replies to the selected provider and may cost money. Nothing is sent at startup.

## Architecture and docs

- [Usage and CLI reference](docs/USAGE.md): commands, plan schema, result fields, exit codes, limits, pricing and CI.
- [Consultation contract](docs/CONSULTATION.md): English-request headless adapters and provider limits.
- [Study and methods](docs/RESEARCH.md) and [references and design background](docs/REFERENCES.md).
- [Design system](docs/DESIGN.md): website palette and terminal color rules.
- Source map: `src/cli.ts` (CLI), `src/swarm.ts` (scheduler), `src/types.ts` (shared types), `src/ui/` (terminal), `src/` adapters and demo, `bench/` (runner), `web/` (site and data), `test/`.

## Contributing and license

Issues and pull requests welcome. Run `npm install` once to install the pinned TypeScript 7.0.2 compiler and Node.js types (the only development dependencies), then `npm run typecheck` and `npm test`. For timing claims, include raw output from `bench/run.ts`.

Copyright (c) 2026 the medjed contributors. [AGPL-3.0-or-later](LICENSE) with the notice term in [NOTICE](NOTICE). MEDJED is a secondary development of [dsh-TUI](https://github.com/ccch1mneyyy/dsh-TUI) and retains its [upstream MIT notice](licenses/dsh-TUI.txt).
