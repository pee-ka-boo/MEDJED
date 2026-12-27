<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/medjed-mark-white.svg">
    <img src="web/medjed-mark.svg" width="120" alt="MEDJED logo">
  </picture>
</p>

<h1 align="center">MEDJED</h1>

<p align="center"><strong>A terminal harness for deciding when to split work, how to combine it and what counts as done.</strong></p>

<p align="center"><a href="https://pee-ka-boo.github.io/MEDJED/#study">Explore the Swarm study</a> · <a href="docs/RESEARCH.md">Research and source checks</a> · <a href="examples/review.json">Example plan</a> · <a href="docs/REFERENCES.md">Attribution</a></p>

One editor needs a release note. The change description and a test count can be checked independently. The final text needs both. MEDJED lets you describe those dependencies, cap the calls and keep a failed check from silently reaching the editor. Use one request for work that shares context. Add a separate reviewer only when the answer could change a decision.

## Run it locally

Linux, Node.js 22.18+ or 24. No npm installation or account is needed for the terminal, tests, demo or experiment.

```sh
git clone https://github.com/pee-ka-boo/MEDJED.git
cd MEDJED
node src/cli.mjs
```

Try `/demo 0` and `/demo 80` in the terminal. They read the same four records. A small cost model selects one bundle for cheap reads and bounded parallelism for simulated waits. The demo uses illustrative setup costs. Live questions use the split you specify.

| Terminal action | Effect |
| --- | --- |
| Tab, then ← → or 1–4 | Inspect Todo, Agents, Groups and Usage. Narrow terminals use the full screen. |
| Esc, PgUp, PgDn | Return to the draft or scroll the focused view. |
| Ctrl+A | Open recent jobs, including failures and completed work. |
| `/goal Prepare release notes`, `/todo Check the test count`, `/done 1` | Maintain local acceptance criteria. |
| `/swarm [Docs/Count] What is 7 minus 2? \|\| [Docs/Menu] Describe a simpler export menu.` | Send two independent questions once. Optional labels stay local. |
| `/swarm on`, `/swarm off`, `/width 2` | Change subsequent splitting at `\|\|` or the concurrency ceiling. |
| `/provider flash`, `/provider codex` | Select the provider for plain input and Swarm. Each prompt starts fresh. |
| `/consult QUESTION` | Ask Codex once, even if Swarm is enabled. |
| `/new`, `/quit`, Ctrl+C | Start a clean session, exit or cancel current work. |

The activity badges count starting and running calls. A reused answer spends no extra call. Groups show only current activity. Job history, usage and drafts are in process memory. No session is restored from a global log.

## Live providers

Plain text, `ask` and `swarm` default to **DeepSeek Flash**. Supply `DEEPSEEK_API_KEY` through your environment when using Flash. MEDJED sends the input and declared prerequisite replies to the official chat endpoint. The model receives no local tools. Never put secrets in prompts. Both providers may incur charges. No provider call runs on startup.

Optional Codex consultation requires a separately installed, signed-in Codex CLI supporting the [0.180.0 exec flags](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/cli.rs). The adapter starts a fresh temporary working directory with a read-only sandbox, ephemeral mode, user configuration ignored, and memory reading, subagents and web search disabled. It passes text over stdin. CLI sign-in and the provider remain external trust boundaries. Read-only mode still permits reads. A missing provider fails explicitly. There is no automatic fallback.

```sh
node src/cli.mjs ask "Explain a stable sort in one paragraph."
node src/cli.mjs swarm --concurrency 2 --max-calls 3 --timeout 90000 < examples/review.json
node src/cli.mjs delegate consult < examples/review.json
```

Use `--provider codex` with `ask` or `swarm` to opt into the same Codex adapter. Plan input is a JSON object with one field, `questions`. Each of the 1–32 rows has a unique `id`, a `prompt` and optional `name`, `group`, `revision`, `dependsOn` and `expect`. Prompts are limited to 32,768 UTF-16 units and plan input to 256 KiB. Use stdin for material you want to keep out of process arguments. Prerequisite replies are untrusted data. Review any final prose before using it.

The scheduler checks the graph before dispatch. Independent questions fill open slots immediately. Exact matches of the rendered prompt and revision share one result within the batch, including in-flight work. Supply the relevant evidence in the prompt and change its revision when it changes. A revision is a cache key and never retrieves evidence by itself. Each consumer evaluates its own expected text. Failure blocks descendants while unrelated work continues. Default limits are two parallel calls, 32 total calls and one 120-second deadline. Maximum width is eight. These are resource limits.

| JSON field | Meaning |
| --- | --- |
| `complete` | A final, nonempty reply arrived without detected truncation. A wrong answer can be complete. |
| `verified` | The response matched `expect` after trimming. Unchecked rows use null. A batch needs every row checked and passing. |
| `ok` | No missing result, truncation, provider failure or failed declared check. Unchecked prose still needs review. |
| `usage` | Calls, reuse, observed peak concurrency, reported input and output, unknown calls and Flash price coverage. |

Exit codes are 0 for an OK batch, 1 for a failed batch, 2 for invalid input and 130 for an interrupted batch. Results preserve plan order. The last task in the example is an explicit synthesis call. No silent voting, retries or extra selection calls run.

## What parallelism buys

Four independent documents, one exact acceptance test, two runs of each implementation. Values are the change in median elapsed time for four parallel readers relative to one bundle.

| Experiment | No added wait | 80 ms per document | Measured batches |
| --- | ---: | ---: | ---: |
| Original study | 7.3–10.8% longer | 48.4–50.9% shorter | 420 |
| Public replication | 5.9–9.2% longer | 46.8–47.3% shorter | 420 |

Both use a real CLI and simulated workers. These measurements describe coordination overhead. They cannot establish model accuracy, a production speedup or the best fixed width.

```sh
node --test
node bench/summary.mjs web/data/*.json
node bench/run.mjs --quick
node bench/run.mjs > run.json
node bench/summary.mjs run.json
```

Read the [study](docs/RESEARCH.md) for the exact timings, negative controls, ten papers with OpenAlex records and four pinned project reviews.

## Accounting and release checks

The CLI counts each unique dispatch once including failures with reported usage. Flash estimates use the response observation time and [published CNY token prices](https://api-docs.deepseek.com/zh-cn/quick_start/pricing). Peak windows are 09:00–12:00 and 14:00–18:00 on Beijing weekdays, excluding the State Council holiday periods for [2026](https://www.gov.cn/zhengce/content/202511/content_7047090.htm) and [2027](https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm). Weekends stay off-peak even on make-up workdays. Other years use the weekday schedule only.

Estimates may differ from provider billing at boundaries. The estimated subtotal in yuan is `(usage.peakUnits + usage.idleUnits) / 100000000`. Compare `priced` with `calls` for coverage. Missing cache data and Codex charges stay unpriced. The offline demo makes zero provider calls.

The npm lockfile contains only this package. [CI](.github/workflows/pages.yml) tests the terminal and experiment, verifies the OSV-Scanner binary digest, and scans the repository including pinned GitHub Actions before deploying the static site. Run `osv-scanner scan source --recursive --x-plugins github/actions --all-vulns .` with OSV-Scanner 2.8.1. External runtimes and provider software are installed separately.

## License

Copyright (c) 2026 the medjed contributors. https://github.com/pee-ka-boo/MEDJED

[AGPL-3.0-or-later](LICENSE) with the notice preservation term in [NOTICE](NOTICE). The adapted terminal layout retains its [upstream MIT notice](licenses/dsh-TUI.txt).
