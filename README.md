<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/medjed-mark-white.svg">
    <img src="web/medjed-mark.svg" width="220" alt="MEDJED mark: a shrouded figure with two eyes and bare feet">
  </picture>
</p>

<h1 align="center">MEDJED</h1>

<p align="center"><strong>Split work when it helps. Check it before it counts.</strong><br>
A terminal orchestrator for Swarm workflows and Super-agent-style delegation, with Codex and Claude on call for a second opinion.</p>

<p align="center">
  <a href="https://github.com/pee-ka-boo/MEDJED/actions/workflows/pages.yml"><img src="https://github.com/pee-ka-boo/MEDJED/actions/workflows/pages.yml/badge.svg?branch=main" alt="Verify and publish"></a>
  <a href="package.json"><img src="https://img.shields.io/badge/Node.js-22.18%2B-3c873a" alt="Node.js 22.18+"></a>
  <a href="package.json"><img src="https://img.shields.io/badge/TypeScript-7.0.2-3178c6" alt="TypeScript 7.0.2"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--or--later-7a2e1f" alt="AGPL-3.0-or-later"></a>
</p>

<p align="center"><a href="#how-swarm-works">How it works</a> · <a href="#super-agent-foundations">Super-agent</a> · <a href="#consultation">Consultation</a> · <a href="#quick-start">Quick start</a> · <a href="#study">Study</a> · <a href="docs/USAGE.md">Usage and CLI reference</a></p>

## Why MEDJED

MEDJED orchestrates caller-defined dependency plans across concurrent Swarm workers. You decide how to split the work and what counts as acceptable; MEDJED validates the graph, controls execution, checks evidence and reports usage. When a second opinion could change a decision, Codex or Claude Code joins through an optional read-only, English-only consultation. The caller owns task definition, evidence review and final delivery.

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
  classDef key fill:#7a2e1d,stroke:#7a2e1d,color:#ffffff
  classDef quiet fill:#f3f0e9,stroke:#7a766e,color:#5d5a54,stroke-dasharray:4 3
  class P,R1,R2,F,D base
  class C key
  class O,S quiet
```

Solid lines are required work. Dashed lines are optional and never hold up the required decision. A reply without an expected answer can continue, but stays marked unverified.

- **Orders dependent work.** Missing or cyclic prerequisites are rejected before any call. A failed prerequisite skips its dependents while unrelated work continues.
- **Keeps optional work optional.** Required tasks fill open slots first; optional branches use spare capacity without reserving required calls, and are cancelled when required work settles.
- **Enforces hard limits.** Concurrency 1–8, call budget 1–32 and a deadline; a worker that ignores abort cannot hold the batch past that deadline.
- **Reuses exact repeats.** Identical prompts with the same revision share one answer within a batch, including in-flight work; each consumer applies its own check and reuse spends no call.
- **Separates finished from checked.** `complete` means a full reply arrived. `verified` means it matched your expected text. Required rows decide batch `ok`, `complete` and `verified`.
- **Accounts for calls.** Calls, reuse, peak concurrency, tokens and priced/unpriced/unknown coverage stay visible; missing usage is never counted as zero.

A concrete two-branch release-note plan is in [`examples/review.json`](examples/review.json).

## Super-agent foundations

MEDJED implements the Super-agent design pattern for terminal workflows. The DeepSeek Harness team's design article, *Exploring Super-agent Design: Towards a More Autonomous Agent System* (October 2026), and its public research prototype [`dsh-superagent-prototype`](https://github.com/deepseek-ai/dsh-superagent-prototype) describe an accountable-delegation model: explicit work and limits, coordination separated from execution, evidence-backed reporting and attention-minimal supervision. MEDJED applies these principles to Swarm plans, budgets, acceptance checks and caller sign-off, with read-only Codex and Claude consultation.

| Design principle | How MEDJED applies it | Reference |
| --- | --- | --- |
| **Explicit, bounded delegation** | Dependency-checked Swarm plans, concurrency/call/deadline limits and optional branches | Super-agent design; Google AI co-scientist; Anthropic orchestrator–workers |
| **Coordination separated from execution** | The caller owns the plan and final decision; workers run single tasks; consultation is read-only | Super-agent router–worker; OpenAI Agents SDK handoffs and guardrails |
| **Verifiable outcomes** | Expected answers distinguish `complete` from `verified`; failed prerequisites stop dependent work | DeepSeek-R1, DeepSeek-Prover-V2 and DeepSeekMath-V2; Anthropic evaluator–optimizer |
| **Bounded loops and stopping** | Every batch has finite calls and a hard deadline; optional work never holds up the required result | Anthropic agent-loop practice; DeepSeek effort tiers; OpenAI Agents SDK runner loop |
| **Context and reuse** | Exact repeats with the same revision share one answer within a batch; usage keeps priced/unpriced/unknown coverage visible | DeepSeek context caching and context-budget reports (design analogy) |
| **Attention-minimal human control** | Limits and acceptance are set once; the caller decides; failures and status stay inspectable | Super-agent attention principle; Anthropic human-in-the-loop practice |

**Further reading.** [Super-agent article and prototype](https://github.com/deepseek-ai/dsh-superagent-prototype) · [DeepSeek-R1](https://arxiv.org/abs/2501.12948) · [DeepSeek-Prover-V2](https://arxiv.org/abs/2504.21801) · [DeepSeekMath-V2](https://arxiv.org/abs/2511.22570) · [DeepSeek-V4.1-Flash](https://arxiv.org/abs/2609.19969) · [Google AI co-scientist](https://arxiv.org/abs/2502.18864) · [Scaling agent systems](https://arxiv.org/abs/2512.08296) · [Google Co-RedTeam](https://arxiv.org/abs/2602.02164) · [Multiagent debate](https://arxiv.org/abs/2305.14325) · [Anthropic: Building effective agents](https://www.anthropic.com/research/building-effective-agents) · [Anthropic: multi-agent research system](https://www.anthropic.com/research/multi-agent-research-system) · [OpenAI Agents SDK](https://openai.github.io/openai-agents-python/running_agents/) · [OpenAI practical guide](https://cdn.openai.com/business-guides-and-resources/a-practical-guide-to-building-agents.pdf) · [OpenAI: Codex agent loop](https://openai.com/index/unrolling-the-codex-agent-loop/). Annotated citations and scope notes are in [References](docs/REFERENCES.md).

These sources are design references, not validation. MEDJED is an independent project, not affiliated with or endorsed by DeepSeek, Google, Anthropic or OpenAI, and its own tests, demos and results are the evidence for its behaviour.

## Consultation

One question, one reviewer, your decision.

| | Codex · default | Claude · by choice |
| --- | --- | --- |
| **Ask about** | Code, architecture, debugging, test strategy | Visual direction, frontend, positioning, business planning |
| **When** | First stop for any technical question | When design or business judgment is worth the higher cost |
| **Command** | `/consult QUESTION` | `/consult --provider claude QUESTION` |

Consultation is text-only and in English. OpenCode remains available as an optional adapter. You choose the reviewer; MEDJED never switches providers for you or routes by topic.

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

**In an offline scheduling study, parallel work paid off when there was waiting to overlap.** We compared four parallel readers with one worker reading all four documents.

| Public replication, median | One bundle | Four parallel | Change |
| --- | ---: | ---: | ---: |
| No added wait, run 1 / run 2 | 165 / 163 ms | 180 / 173 ms | 9.2% / 5.9% slower |
| 80 ms per document, run 1 / run 2 | 484 / 485 ms | 258 / 256 ms | 46.8% / 47.3% faster |

Simulated workers on one small task: these are offline scheduling timings, not model quality or production speed. The original implementation showed the same pattern; see the [study and methods](docs/RESEARCH.md) and raw data in [`web/data/`](web/data). Reproduce with `node bench/summary.ts web/data/*.json` and `node bench/run.ts --quick`.

## Limits

- Checks are exact text matches after trimming. Prose still needs a reader.
- Optional branches are best-effort; only required rows decide the batch result.
- You choose how to split live work and set concurrency; MEDJED does not find the best split or auto-tune width.
- MEDJED keeps session history in memory and does not retry. Provider CLIs can retry requests internally.
- Live calls send your prompt and any prerequisite replies to the selected provider and may cost money. Nothing is sent at startup.

## Architecture and docs

- [Usage and CLI reference](docs/USAGE.md): commands, plan schema, result fields, exit codes, limits, pricing and CI.
- [Consultation contract](docs/CONSULTATION.md): English-only headless adapters and provider limits.
- [Study and methods](docs/RESEARCH.md) and [references and design foundations](docs/REFERENCES.md).
- Source map: `src/cli.ts` (CLI), `src/swarm.ts` (scheduler), `src/types.ts` (shared types), `src/ui/` (terminal), `src/` adapters and demo, `bench/` (runner), `web/` (site and data), `test/`.

## Contributing and license

Issues and pull requests welcome. Run `npm install` once to install the pinned TypeScript 7.0.2 compiler and Node.js types (the only development dependencies), then `npm run typecheck` and `npm test`. For timing claims, include raw output from `bench/run.ts`.

Copyright (c) 2026 the medjed contributors. [AGPL-3.0-or-later](LICENSE) with the notice term in [NOTICE](NOTICE). The adapted terminal layout retains its [upstream MIT notice](licenses/dsh-TUI.txt).
