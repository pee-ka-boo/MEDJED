# Usage and CLI reference

[Back to the README](../README.md) · [Study and methods](RESEARCH.md) · [References and attribution](REFERENCES.md)

This is the detailed companion to the README: terminal keys and commands, the non-interactive CLI, the plan schema and result fields, limits, pricing estimates and release checks.

## Terminal

```sh
node src/cli.ts
```

The terminal starts with provider `flash`, Swarm off and width 2. When Swarm is off, plain input goes to the selected provider; `/swarm A || B` splits only the current input at `||`, while bare `/swarm` toggles persistent split mode for later input.

### Keys

| Key | Effect |
| --- | --- |
| Tab | Focus the sidebar. |
| ← → or 1–4 | Select the Todo, Agents, Groups or Usage tab while the sidebar is focused. Narrow terminals use the full screen. |
| Esc | Return to the draft. |
| PgUp, PgDn | Scroll the focused view or the draft view. |
| Ctrl+A | Show all recent jobs, including failures and completed work. |
| Enter | Send the draft, or run a command. |
| Ctrl+U | Clear the draft. |

The terminal does not bind Ctrl+C or Ctrl+Shift+C; use `/quit` to exit. A running batch is not
cancelled by keyboard input.

In non-interactive CLI runs, Ctrl+C keeps the operating system's default signal behaviour;
the CLI installs no application-level interrupt handler.

### Commands

| Command | Effect |
| --- | --- |
| `/help` | List controls. |
| `/demo 0`, `/demo 80` | Run the local four-document check with 0 or 80 ms simulated wait per document. Bare `/demo` uses 80. |
| `/consult QUESTION`, `/consult --provider claude QUESTION`, `/consult --provider opencode QUESTION` | Ask one question; English is requested and character-filtered. The default is Codex. Swarm stays unchanged. |
| `/swarm A \|\| B` | Send independent questions once for this turn. |
| `/swarm on`, `/swarm off`, `/swarm` | Split subsequent plain input at `\|\|`; bare `/swarm` toggles. |
| `/provider flash`, `/provider codex`, `/provider claude`, `/provider opencode` | Select the provider for plain input and Swarm. Each prompt starts fresh. |
| `/width 2` | Set the concurrency ceiling (1–8). |
| `/goal TEXT` | Set the local objective shown in the sidebar. |
| `/todo TEXT`, `/done N` | Maintain local acceptance criteria; toggle item N. |
| `/agents`, `/groups`, `/usage`, `/panel` | Open a sidebar tab or toggle the sidebar. |
| `/new`, `/quit` | Start a clean session or exit. |

Route consultations by difficulty, not size: Codex is the default for heavy technical work; `/consult --provider claude` is for genuinely difficult reasoning, architecture, UX or business questions, or a consequential uncertainty left after Codex. Codex and Claude charges stay unpriced; Flash estimates use published token prices and OpenCode amounts are estimates. Check current billing and keep briefs compact. One provider serves each batch, with no automatic fallback. See [headless consultation](CONSULTATION.md).

Optional labels at the start of a `/swarm` question (`[Group/Name] prompt`) stay local and appear in the sidebar only when each part is 1–28 Unicode code points; malformed `[.../...]` labels are rejected and other bracket text is sent as prompt text. Plan JSON `name` and `group` fields allow up to 64 UTF-16 units. Activity badges count running calls. A reused answer spends no extra call. Groups show only current activity. Job history, usage and drafts are in process memory. No session is restored from a global log.

### Demo plans

`/demo 0` and `/demo 80` read the same four records. A small cost model selects one bundle for cheap reads and bounded parallelism for simulated waits. The terminal's `/width` (default 2) caps the plan; the CLI `demo` command defaults to width 4. The estimated setup and dispatch costs are illustrative (5 ms and 3 ms in `src/demo.ts`). Live questions use the split you specify. The demo makes zero provider calls.

## Non-interactive CLI

`node src/cli.ts --help` lists the commands.

```sh
node src/cli.ts ask "Explain a stable sort in one paragraph."
node src/cli.ts swarm --concurrency 2 --max-calls 3 --timeout 90000 < examples/review.json
node src/cli.ts delegate consult < examples/review.json
node src/cli.ts demo --wait 0
```

Use `--provider flash|codex|claude|opencode` with `ask` or `swarm`. The `delegate consult` command accepts `codex`, `claude` or `opencode`. Set limits with `--concurrency 1..8`, `--max-calls 1..32` and `--timeout 1..900000` (ms). `demo` accepts `--wait 0` or `--wait 80`. Use stdin for plan input and for material you want to keep out of process arguments. Prerequisite replies are untrusted data. Review any final prose before using it.

### Example plan

[`examples/review.json`](../examples/review.json) has one checked row (`sum`, expecting `5`) and two unchecked rows (`note` and `release`). `release` depends on both. If `sum` fails its check or is truncated, `release` is skipped and only `sum` and `note` are sent.

Because `note` and `release` have no `expect`, the example's batch-level `verified` is `false` even when `ok` is `true`.

## Plan JSON schema

Input is a JSON object with one field, `questions`; any other top-level field is rejected. Plan input is limited to 256 KiB (262,144 bytes).

| Field | Required | Meaning |
| --- | --- | --- |
| `questions` | yes | 1–32 rows, including at least one required row. |
| `id` | yes | Unique within the plan; 1–64 letters, digits, dots, underscores or hyphens. |
| `prompt` | yes | Non-empty string, at most 32,768 UTF-16 units. |
| `dependsOn` | no | Array of unique prerequisite IDs. Missing or cyclic prerequisites are rejected before any call. |
| `expect` | no | Non-empty expected text, compared after trimming. |
| `revision` | no | String up to 256 UTF-16 units. A cache key; it never retrieves evidence by itself. |
| `name`, `group` | no | Labels up to 64 UTF-16 units, without control or bidi characters. |
| `optional` | no | Boolean. Optional branches run only with spare concurrency and budget; required work is admitted first. A required row may not depend on an optional prerequisite. |

Unknown row fields are rejected. The rendered prompt plus its prerequisite replies must stay within 65,536 characters; longer combined input fails that row.

## Scheduling, reuse and limits

The scheduler checks the graph before dispatch. Independent required questions fill open slots immediately; optional branches use spare slots without reserving calls needed by unstarted required work. Exact matches of the rendered prompt and revision share one result within the batch, including in-flight work; each consumer evaluates its own `expect` check. Supply the relevant evidence in the prompt and change its revision when it changes.

Failure blocks descendants while unrelated work continues. When all required rows settle, pending and running optional branches are cancelled so they do not hold up the final decision once required work has settled. A running optional branch can still occupy a slot when required work becomes ready, so it can delay that work until the slot frees. The scheduler aborts at the deadline and ignores late results; synchronously blocked workers can delay when enforcement runs. Defaults are concurrency 2, 32 total calls and a 120,000 ms deadline. Maximum width is 8; maximum timeout is 900,000 ms. One deadline covers all queued and running work. CLI commands accept `--concurrency`, `--max-calls` and `--timeout`; the terminal UI exposes only `/width` for concurrency. These are resource limits, not quality guarantees. The last task in the example is an explicit synthesis call. MEDJED never adds votes, retries or selection calls. A CLI can retry internally.

## Results and exit codes

| Field | Meaning |
| --- | --- |
| `ok` | True when every required row is ok: no missing result, truncation, provider failure or failed declared check. Optional failures are reported without failing this decision. Unchecked prose still needs review. |
| `complete` | True when every required row produced a full, nonempty reply without detected truncation. A wrong answer can be complete. |
| `verified` | True only when every required row has `verified: true`. |
| `elapsedMs` | Wall time for the batch. |
| `usage` | Counters described below. |
| `results` | Rows in plan order. |

The CLI adds `provider`; the demo also returns `plan` (`mode`, `width`, `estimateMs`). Row fields are `id`, `ok`, `status` (`completed`, `failed`, `skipped` or `cancelled`), `complete`, `verified`, `report` (reply text, when any), `truncated`, `error` (for failed, skipped or cancelled rows) and optional `name`, `group`, `reusedFrom` and `optional` (true on optional branches).

Row-level `verified` is `null` without an `expect` check, `true` or `false` with one, and `false` for rows that never produced an answer (failed, skipped or cancelled). A truncated unchecked row reports `verified: null`. A batch needs every required row checked and passing.

| `usage` field | Meaning |
| --- | --- |
| `calls` | Unique dispatches, including failed calls. A reused answer spends no call. |
| `reused` | Rows served by an exact cache match within the batch. |
| `peak` | Observed peak concurrency. |
| `input`, `output` | Reported input and output tokens. |
| `unknown` | Calls whose token counts were not reported completely. |
| `unpriced` | Calls with complete token counts but no usable rate window or price units. |
| `priced`, `peakUnits`, `idleUnits` | Flash price coverage and integer 10^-8 CNY subtotals for peak and off-peak windows. `priced + unpriced + unknown` equals `calls`. |

Exit codes are `0` for an OK batch, `1` for a failed batch and `2` for invalid input.

## Live providers

Plain text, `ask` and `swarm` default to **DeepSeek Flash**. Supply `DEEPSEEK_API_KEY` through your environment. MEDJED sends the input and declared prerequisite replies to the official chat endpoint. The model receives no local tools. Never put secrets in prompts. Any live provider can incur charges. No provider call runs on startup.

Read the [headless consultation guide](CONSULTATION.md) for English input and output checks, adapter versions, account setup and isolated runs. OpenCode uses Flash via a standalone CLI with a temporary home. Claude Code runs with tools disabled in print mode.

Optional Codex consultation requires a separately installed, signed-in Codex CLI supporting the [0.180.0 exec flags](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/cli.rs). The adapter starts a fresh temporary working directory with a read-only sandbox, ephemeral mode, user configuration ignored, and memory reading, subagents and web search disabled. It passes text over stdin. CLI sign-in and the provider remain external trust boundaries. Read-only mode still permits reads. A missing provider fails explicitly. There is no automatic fallback.

## Accounting

The CLI counts each unique dispatch once including failed calls. Flash estimates use the response observation time and [published CNY token prices](https://api-docs.deepseek.com/zh-cn/quick_start/pricing). Peak windows are 09:00–12:00 and 14:00–18:00 on Beijing weekdays, excluding the State Council holiday periods for [2026](https://www.gov.cn/zhengce/content/202511/content_7047090.htm) and [2027](https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm). Weekends stay off-peak even on make-up workdays. Other years use the weekday schedule only.

Estimates may differ from provider billing at boundaries. The estimated subtotal in yuan is `(usage.peakUnits + usage.idleUnits) / 100000000`. Compare `priced` with `calls` for coverage. Missing cache data, Codex charges and Claude charges stay unpriced. The offline demo makes zero provider calls.

## Release checks and CI

The npm lockfile pins only development tooling: TypeScript 7.0.2 and the Node.js type definitions with their packages. There are no runtime dependencies. [CI](../.github/workflows/pages.yml) verifies the public source and package surface, checks the OSV-Scanner binary digest and scans the repository including pinned GitHub Actions before installing development dependencies with `npm ci --ignore-scripts`, running `npm run typecheck`, and then running the tests and experiment; it deploys the static site afterwards. Run `osv-scanner scan source --recursive --x-plugins github/actions --all-vulns .` with OSV-Scanner 2.8.1. External runtimes and provider software are installed separately.

Local reproduction:

```sh
npm run typecheck
npm run verify:public-surface
node --test "test/**/*.test.ts"
node bench/summary.ts web/data/*.json
node bench/run.ts --quick
node bench/run.ts > run.json
node bench/summary.ts run.json
```

## License

Copyright (c) 2026 the medjed contributors. https://github.com/pee-ka-boo/MEDJED

[AGPL-3.0-or-later](../LICENSE) with the notice preservation term in [NOTICE](../NOTICE). The adapted terminal layout retains its [upstream MIT notice](../licenses/dsh-TUI.txt).
