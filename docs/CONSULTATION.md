# Headless consultation

Use one reviewer for a specific uncertainty. Give it only the evidence it needs. Keep the final decision with the caller. For two independent facts, use two questions and an explicit call budget. A reviewer is optional. It cannot certify its own answer.

## Provider roles

Route by difficulty, not size. Codex is the default for heavy technical work: complex implementation, debugging, code analysis, test strategy, and large or repetitive tasks. Claude Code is selected explicitly for genuinely difficult reasoning, architecture, UX/visual or business questions, or when a consequential uncertainty remains after Codex's answer; send only the unresolved question with compact context and keep routine code work on Codex. MEDJED reports usage but does not price Codex or Claude calls, so check current provider billing before choosing on cost. Route directly to Claude when that need is clear upfront; use both only for high-consequence, hard-to-reverse decisions with real residual uncertainty, as separate single-provider batches reconciled against evidence. Do not consult for routine lookups or deterministic fixes.

Useful difficulty signals are competing hypotheses that survive checks, coupled cross-system invariants, underspecified trade-offs, weak verifiability, or a demonstrated reasoning failure after a substantive attempt. OpenCode remains an optional adapter. MEDJED never switches providers automatically, and one provider serves each batch.

## Choose one provider

```sh
node src/cli.ts delegate consult --provider codex < examples/review.json
node src/cli.ts delegate consult --provider claude < examples/review.json
node src/cli.ts delegate consult --provider opencode < examples/review.json
```

Each line is a separate example and can incur charges. The default for `delegate consult` and `/consult` is Codex. In the terminal, try `/consult --provider claude Should a narrow-terminal diff collapse unchanged lines or keep both panes?` to ask once without changing session settings. The analogous `/consult --provider opencode` selects OpenCode. The session command `/provider` and CLI commands `ask` and `swarm` accept `flash`, `codex`, `claude` and `opencode`. Direct Flash remains multilingual and is the default for ordinary input.

Use an English question with the three headless CLIs. MEDJED checks every prompt before dispatch, sets an English locale, adds an English-only instruction and checks the response before accepting it. The local check allows ASCII, tabs, line breaks, punctuation, currency and math symbols. It rejects other scripts, accented letters and emoji. It cannot distinguish all languages written in ASCII. No translation, fallback provider or extra reviewer is invoked. Local group and task labels are kept out of provider prompts.

| Adapter | Tested command contract | Completion check |
| --- | --- | --- |
| [Codex CLI 0.180.0](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/cli.rs) | Signed-in CLI, ephemeral read-only execution, user config ignored, shell, web, plugins, memory reads and subagents disabled | Final message and completed turn, no fatal events or tool execution |
| [Claude Code 2.1.358](https://code.claude.com/docs/en/cli-reference) | Signed-in CLI or `ANTHROPIC_API_KEY`, print mode, safe mode, no built-in tools, no persisted session, one turn | A [successful result](https://code.claude.com/docs/en/headless) with `is_error: false`, one turn and a normal stop |
| [OpenCode CLI 2.6.7](https://opencode.ai/docs/cli/commands/) | V2 standalone CLI, temporary home, `DEEPSEEK_API_KEY`, DeepSeek Flash, archived single-step agent with [deny-all permissions](https://opencode.ai/docs/permissions/) | One session and message, nonempty text, matching normal step finish, no error or tool event |

Use trusted CLI binaries. Set an absolute executable path in `MEDJED_CODEX_BIN`, `MEDJED_CLAUDE_BIN` or `MEDJED_OPENCODE_BIN` when the command on PATH is a wrapper that changes defaults or depends on a persistent home. The child receives its question via stdin and a limited environment. CLI authentication, managed settings, binaries and provider retention remain external trust boundaries. Temporary working directories do not prevent filesystem reads. Keep secrets out of input and avoid putting sensitive text in shell arguments.

The deadline and concurrency limit apply to the entire plan. Each distinct dispatch increments the call count. The CLI itself may retry HTTP requests. MEDJED cannot impose a provider-side spending cap. Truncated replies fail acceptance. Unchecked prose still needs review. The terminal keeps separate counters per provider. Claude cache reads and writes are included in input, Codex cached input is already included, and OpenCode reports separate input, cache, output and reasoning components. OpenCode Flash amounts are estimates. An observed internal retry makes OpenCode usage unknown. Codex and Claude amounts remain unpriced.

## Local startup check (one-off, not a benchmark)

On Linux and Node 22.23.4, each CLI answered the same short question five times against a local HTTP fixture with a fixed reply. Each run included process startup, a fresh working directory and final result validation. The fixture saw an English instruction and zero tools on every request. The CLI elapsed times in milliseconds were as follows.

| CLI | Samples | Median |
| --- | --- | ---: |
| Codex | 158, 115, 111, 118, 109 | 115 |
| Claude Code | 160, 137, 117, 118, 123 | 123 |
| OpenCode | 860, 799, 762, 777, 797 | 797 |

This measures local overhead on one host. It excludes real inference, network latency and billed cost. The small timing difference between Codex and Claude Code cannot establish a winner. Direct Flash avoids the extra OpenCode startup when both routes would ask Flash the same question. They are not independent model votes. The five samples per CLI are shown above; the original timing fixture is not part of this repository.

Run `node --test test/cli.test.ts test/consult.test.ts` to check the protocol fixtures offline. These tests use synthetic executables and do not reproduce the timing table. To compare real reviewers, freeze a set of document questions and answer keys, randomize the order, then compare verified success, corrections, regressions, time to acceptance and billed cost per accepted result.
