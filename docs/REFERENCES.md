# References and attribution

## Terminal design

- [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness) provides the upstream harness context.
- [dsh-TUI](https://github.com/ccch1mneyyy/dsh-TUI) by chimney is the source of the terminal layout lineage. The wordmark, split sizing and activity helpers in [layout.mjs](../src/ui/layout.mjs) are adapted under its [MIT license](../licenses/dsh-TUI.txt). MEDJED supplies its own runner, input handling, provider adapters, session state, experiment and website.
- [dsh-std](https://github.com/T-Auto/dsh-std), [dsh-ui-whale](https://github.com/lhh010/dsh-ui-whale) and [dsh-anchored-standard](https://github.com/xiaobright/dsh-anchored-standard) are related community projects for further reading.

## Contracts and evidence

- [Codex JSON events](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/exec_events.rs#L9-L75) and [message phases and recoverable notices](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/exec_events.rs#L149-L166) document the optional consultation protocol.
- [DeepSeek API](https://api-docs.deepseek.com/api/create-chat-completion) documents chat response fields. [CNY rates](https://api-docs.deepseek.com/zh-cn/quick_start/pricing) and the [2026 holiday calendar](https://www.gov.cn/zhengce/content/202511/content_7047090.htm) inform local accounting.
- [Research notes](RESEARCH.md) pair paper versions with OpenAlex records and pin the inspected sources for LangGraph, mini-SWE-agent, CAID and OpenAI Agents SDK.

These links credit related work. The harness requires no npm dependencies. The providers and referenced projects are distributed independently.
