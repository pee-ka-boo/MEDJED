# References and attribution

## Terminal design and attribution

- [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness) provides the upstream harness context.
- [dsh-TUI](https://github.com/ccch1mneyyy/dsh-TUI) by chimney is the upstream project; MEDJED is a secondary development of it. The terminal layout, wordmark geometry, split sizing and activity helpers are adapted under its [MIT license](../licenses/dsh-TUI.txt). MEDJED supplies its own runner, input handling, provider adapters, session state, experiment and website.
- [dsh-std](https://github.com/T-Auto/dsh-std), [dsh-ui-whale](https://github.com/lhh010/dsh-ui-whale) and [dsh-anchored-standard](https://github.com/xiaobright/dsh-anchored-standard) are related community projects for further reading.

## Contracts and evidence

See [headless consultation](CONSULTATION.md) for CLI contracts, English checks, local startup checks and provider-specific usage.

- [Codex JSON events](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/exec_events.rs#L9-L75) and [message phases and recoverable notices](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/exec_events.rs#L149-L166) document the optional consultation protocol.
- [DeepSeek API](https://api-docs.deepseek.com/api/create-chat-completion) documents chat response fields. Local accounting uses [CNY rates](https://api-docs.deepseek.com/zh-cn/quick_start/pricing) and the State Council holiday notices for [2026](https://www.gov.cn/zhengce/content/202511/content_7047090.htm) and [2027](https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm).
- [Research notes](RESEARCH.md) pair paper versions with OpenAlex records and pin the inspected sources for LangGraph, mini-SWE-agent, CAID and OpenAI Agents SDK.

These links credit related work. The harness has no runtime npm dependencies; TypeScript 7.0.2 and Node.js type definitions are development-only `devDependencies`. The providers and referenced projects are distributed independently.

## Design context and related reading

These sources provide context, not validation. Their experiments were not reproduced here, and only MEDJED's tests, demo and recorded study establish MEDJED's behaviour. MEDJED is an independent project, not affiliated with, sponsored by or endorsed by the organisations below. Names identify sources only; trademarks belong to their owners. Accessed 2026-12-27.

- **DeepSeek Harness Team (DeepSeek 产品部).** (2026, October 31). *Super-agent 设计探索：迈向更自主的 Agent 系统* [*Exploring Super-agent Design: Towards a More Autonomous Agent System*] [Technical design article]. WeChat Official Account. <https://mp.weixin.qq.com/s/zoS7GlReWPhfCjENGxXCdg>.
  - **Source type:** technical article, not an arXiv preprint or peer-reviewed paper. The authors describe a route-validation prototype, not an official product; reported experiments are preliminary. The WeChat page may require a captcha; its title and date are corroborated by secondary reports.
  - **Relationship:** design context. MEDJED adapts a narrower terminal subset (caller-owned plans, explicit limits, expected-answer checks, read-only consultation and caller review). The article's and prototype's event Sources, Tickets, transactional outbox and autonomous workflows are not implemented.
- **DeepSeek Harness Team.** (2026). *dsh-superagent-prototype* (commit `8c32a9d`, MIT) [Computer software]. GitHub. <https://github.com/deepseek-ai/dsh-superagent-prototype/tree/8c32a9d>.
  - **Source type:** public research prototype, adapted for publication and not identical to the internal system; its README calls it research code, not production-ready software.
- **Anthropic.** (2024, December 19). *Building effective agents*. <https://www.anthropic.com/research/building-effective-agents>. Engineering guidance on deterministic workflows, prompt chaining, routing, parallelization, orchestrator–workers and evaluator–optimizer patterns, including cost and compounding-error cautions.
- **Anthropic.** (2025, June 13). *How we built our multi-agent research system*. <https://www.anthropic.com/research/multi-agent-research-system>. Engineering report on lead-agent decomposition, isolated subagent contexts, delegation briefs and centralised synthesis; it also notes synchronous bottlenecks and token cost.
- **OpenAI.** *OpenAI Agents SDK* — Agent orchestration, Running agents, Handoffs, Guardrails, Human-in-the-loop, Sessions, Tracing and Usage. <https://openai.github.io/openai-agents-python/>. Product documentation; the runner loop has a default 10-turn cap. MEDJED uses its own scheduler and does not implement this SDK.
- **OpenAI.** *A practical guide to building agents* (2025 PDF; 2026 web guide). <https://cdn.openai.com/business-guides-and-resources/a-practical-guide-to-building-agents.pdf>, <https://openai.com/business/guides-and-resources/a-practical-guide-to-building-ai-agents/>. Engineering guidance on manager versus handoff patterns, risk-tiered tools, guardrails and human intervention.
- **Kim et al., Google Research / Google DeepMind / MIT.** (2026). *Towards a Science of Scaling Agent Systems* (arXiv:2512.08296 v3). <https://arxiv.org/abs/2512.08296v3>. Research preprint on coordination structure and error amplification across configurations and benchmarks; MEDJED cites it for motivation and does not reproduce its experiments.
- **Du et al., MIT CSAIL and Google Brain.** (2024). *Improving Factuality and Reasoning in Language Models through Multiagent Debate* (arXiv:2305.14325, ICML 2024). <https://arxiv.org/abs/2305.14325>. Reports that multi-agent debate can improve factuality on several reasoning tasks. MEDJED does not implement debate; consultation is optional and advisory, and evidence overrides agreement.
- **Shi, Zhang and Cui (Peking University / DeepSeek-AI).** (2026). *A Programming Paradigm for Spatiotemporal Composability* (arXiv:2608.25512). <https://arxiv.org/abs/2608.25512>. Describes effect tracking, coeffect resolution and a component loader implemented in Cordis. Related programming-model background, not a description of MEDJED.
- **DeepSeek-AI.** (2025). *DeepSeek-R1: Incentivizing Reasoning Capability in LLMs via Reinforcement Learning* (arXiv:2501.12948); *DeepSeek-Prover-V2: Advancing Formal Mathematical Reasoning via Reinforcement Learning for Subgoal Decomposition* (arXiv:2504.21801); *DeepSeekMath-V2: Towards Self-Verifiable Mathematical Reasoning* (arXiv:2511.22570). <https://arxiv.org/abs/2501.12948>, <https://arxiv.org/abs/2504.21801>, <https://arxiv.org/abs/2511.22570>. Related reading on learned reasoning and formal verification. MEDJED's `expect` checks compare trimmed text; they are not learned verification, formal proof or a claim about these models.
- **OpenAI.** *Unrolling the Codex agent loop*. <https://openai.com/index/unrolling-the-codex-agent-loop/>. Engineering account of a terminal-oriented coding-agent loop, cited for context only.

## How to read the relationship

- **Implemented in MEDJED:** dependency-checked Swarm plans, explicit budgets and deadlines, expected-answer checks, late-result rejection at the deadline, read-only Codex/Claude consultation and inspectable results.
- **Adapted or independently similar:** router–worker role separation, bounded agent loops, caller-owned acceptance and usage visibility.
- **Not implemented / backlog:** durable effects and outbox, event Sources/Triggers, crash recovery for orphaned Swarm attempts, attempt-scoped idempotent admission, prompt version history and a persistent attention ledger.
