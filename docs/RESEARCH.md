# When does Swarm pay off?

[Interactive comparison](https://pee-ka-boo.github.io/MEDJED/#study) · [Runner](../bench/run.ts) · [Recompute the statistics](../bench/summary.ts)

The unit of success is a deliverable that passes the same check across all plans. Four document reads make a useful control. Their answers are unambiguous, so we can isolate the time spent starting workers and waiting for independent inputs.

## Two studies

Times below are median milliseconds per batch. Within each pair the left value is run 1, the right is run 2.

| Execution plan | Original, 0 ms | Original, 80 ms | Public, 0 ms | Public, 80 ms |
| --- | ---: | ---: | ---: | ---: |
| One bundle | 174.44 / 129.62 | 496.86 / 455.50 | 165.01 / 163.39 | 484.38 / 484.93 |
| Four serial calls | 246.52 / 214.25 | 605.17 / 523.20 | 391.27 / 390.10 | 715.39 / 715.79 |
| Four calls, width 2 | 204.49 / 163.35 | 400.59 / 325.71 | 244.01 / 240.64 | 400.96 / 400.53 |
| Four calls, width 4 | 187.17 / 143.62 | 256.47 / 223.78 | 180.18 / 172.95 | 257.85 / 255.69 |
| Eight calls, width 4 | 257.16 / 174.98 | 381.34 / 334.76 | 266.52 / 263.11 | 425.34 / 417.94 |

- **Original** · [Run 1](../web/data/samples.json) and [run 2](../web/data/repeat.json). At 80 ms four workers were faster than one bundle in 42 of 42 paired rounds. At zero added wait they won 9 of 42. Repeating all reads added 48.7% and 49.6% to the four-worker medians with waits, returning zero new facts.
- **Public replication** · [Run 1](../web/data/public1.json) and [run 2](../web/data/public2.json). Four workers won 42 of 42 paired rounds with waits and 4 of 42 without. The median reduction with waits was 46.8–47.3%. Without waits the extra processes added 5.9–9.2%. Duplicating all reads increased elapsed time by 63.5–65.0% in the waiting condition.

The single bundle is the baseline because it can return every fact in one call. Four serial calls pay for process startup four times. Comparing only against serial calls would exaggerate the benefit of parallelism.

## Method and reproducibility

Each run measures five plans at two delays over 21 rounds after a discarded warm-up round. The same seed (426) shuffles the ten conditions within each round. Each implementation resets its generator for run 2. The studies use different generators. Two runs of 210 batches give 420 samples per implementation, so both implementations cover 840 measured batches in total; warm-up rounds and controls are excluded. One sample is a full batch, not an individual worker. P50 and P95 are sorted observations 11 and 20. Changes divide the difference of two within-run medians by the baseline median. Paired wins compare elapsed times at the same round index.

The timer covers a cold CLI launch, separate worker processes, message parsing and a comparison against the exact four document/color pairs. A worker sleeps once per document. The repeated arm deliberately assigns a new revision to identical input in the public implementation to force all eight calls. The original used a Python fixture. The public replication uses a Node.js fixture in a temporary directory with no provider on its executable search path. Both ran on Linux with Node.js 22.23.4. Timing varies with host load. The public runner reproduces the workload and checks. The earlier implementation is represented by its raw samples. The published datasets predate the TypeScript migration; `bench/run.ts --quick` measures one round after warm-up, while a full run uses 21 rounds per condition.

Run these commands from the repository root. A quick run exercises one measured round after warm-up. Omit it for the two complete runs.

```sh
node bench/summary.ts web/data/*.json
node bench/run.ts --quick
node bench/run.ts > first.json
node bench/run.ts > second.json
node bench/summary.ts first.json second.json
```

**Negative controls** run outside the timed sample. One reader returned purple for a blue document. The second control exceeded the output cap. Both fooled the original process-success check. The public adapter rejects the cut answer and still needs an independent fact check for the wrong color. The answer key rejected both controls in every run. Isolated reuse and voting cases are outside the timing datasets and excluded from all counts above.

## What to ship and what to measure next

Start with one owner and explicit acceptance criteria. Keep dependent edits under one owner. Bundle work sharing most of the context. Parallelize independent waits and distinct evidence. Review a disputed claim only when the outcome can change the deliverable. Keep a checked answer if the reviewer supplies no stronger evidence. In the public example two branches feed a named final editor. This last step has its own budget cost.

The scheduler enforces dependency order, exact reuse within a batch, a call ceiling and a shared deadline. It does not infer semantic equivalence or choose an optimal live width. The local demo's estimate compares one setup plus serial waits against one setup plus three extra dispatch costs and the longest wave of waits. Its assumed costs are illustrative. Real plans use an explicit limit. Tasks are required unless marked `optional`; optional branches use spare capacity and are cancelled once required work settles.

| Measure | Definition for a live trial |
| --- | --- |
| Verified success rate | Deliverables passing an independent check by deadline divided by all assigned tasks |
| Time to verified result | P50 and P95 through the final check, with deadline failures reported separately |
| Cost per verified success | All billed work including retries, reviews and failures divided by verified successes, with missing charges reported |
| Unique evidence | Distinct accepted facts with source and revision |
| Review regression rate | Previously correct answers invalidated by review divided by correct answers reviewed |
| Duplicate work | Repeated work with no change in accepted evidence, as a fraction of all executed work |

A live trial should freeze input revisions and acceptance tests, randomize strategy order, keep model budgets comparable and compare cost or delay at the same quality threshold. These offline timings cannot support model accuracy or billing claims.

For real tasks, compare success at the same acceptance threshold. Track median and P95 time to a verified result, cost per success including retries, new facts, duplicate work and how often review spoils a correct answer.

## External evidence and its limits

We searched OpenAlex for work on budgeted single versus multi-agent systems, software engineering, parallel latency and debate. We matched titles and identifiers against arXiv PDFs, including revised versions. The links pair the version used for the figures with its OpenAlex work record. A merged publication record can have a different DOI or publication date from the preprint. This is a targeted review of contrasting results. Citation counts and repository stars played no role.

### Which kinds of work benefit?

| Evidence | Comparison | Implication and limit |
| --- | --- | --- |
| [Kimi K2.5 v2](https://arxiv.org/abs/2602.02276v2) · [OpenAlex](https://openalex.org/W7127380112) · Sections 3 and 5.2, Table 6, Fig. 8 | WideSearch Item-F1 rose from 72.7 to 79.0. Time to a target score improved by 3–4.5× in that setting. The training objective accounts for the longest branch at each stage. | Measure time to the same quality. The system trained its orchestrator with PARL and used self-hosted subagents. A prompt and a CPU count cannot reproduce that training. |
| [Towards a Science of Scaling Agent Systems v3](https://arxiv.org/abs/2512.08296v3) · [OpenAlex](https://openalex.org/W7114795442) · Sections 4.1–4.2, Fig. 2, Table 16 | 260 configurations across six benchmarks. Centralized Finance Agent scored 0.631 vs 0.349 solo. Centralized PlanCraft scored 0.282 vs 0.568. SWE-bench Verified means were 0.522 solo, 0.511 hybrid, 0.506 centralized and 0.444 independent. | Split by dependency structure. The software subset had just 20 tasks per cell and broad intervals. Avoid turning its fitted capability threshold into a rule for this model. |
| [Effective Strategies for Asynchronous Software Engineering Agents v2](https://arxiv.org/abs/2603.21489v2) · [OpenAlex](https://openalex.org/W7140221948) · Sections 3.2–3.4, 4.1–4.2, Tables 2–3, Fig. 3 | Commit0-Lite with Claude Sonnet 4.5 rose from 53.1 to 59.1 with a manager and four engineers, at 692.6 → 1,583.2 seconds and 1.9 → 8.1 reported cost units. Soft isolation scored 56.1. Moving from four to eight engineers decreased performance. | +6.0 score points cost 2.29× the elapsed time and 4.26× the reported spend. Iteration allowances differed. A quality win cannot be quoted as a speed win. |
| [A Two-Tier Perspective on Inference-Time Parallelism v1](https://arxiv.org/abs/2608.05791v1) · [OpenAlex](https://openalex.org/W7201884017) · Table 2 | GAIA level 2 with five replicas, balanced vs aggressive splitting, gave 37% vs 25% accuracy, 188 vs 174 seconds and 99k vs 124k tokens. At three replicas under balanced splitting the selected answer scored 32%, while at least one candidate was right on 44%. | Separate producing multiple complete answers from dividing one answer into parts. A 12-point selection gap is a reason to examine the verifier. These are configuration-specific results on Magentic-One. |
| [Single-Agent LLMs Outperform Multi-Agent Systems on Multi-Hop Reasoning Under Equal Thinking Token Budgets v2](https://arxiv.org/abs/2604.02460v2) · [OpenAlex](https://openalex.org/W7150848504) · Table 1 | At 100 thinking tokens the average standard single-agent score was 0.290 vs debate 0.370. At 1,000 it was 0.418 vs 0.388. | Test multiple budgets. A thinking-token allowance differs from total input, output, tool and review cost. This is multi-hop QA. |

### When should review or discussion be added?

| Evidence | Comparison | Implication and limit |
| --- | --- | --- |
| [Single-agent or Multi-agent Systems? Why Not Both?](https://arxiv.org/abs/2505.18286v1) · [OpenAlex](https://openalex.org/W4414581125) · §4.2, Table 4 | On HumanEval, single / multi / cascade scored 90.2 / 93.3 / 94.5 with 516.91 / 2,100.96 / 721.88 normalized tokens. | A cascade depends on cheap reliable validation. A production checker cannot use the hidden answer key that scores the experiment. |
| [Debate or Vote v2](https://arxiv.org/abs/2508.17536v2) · [OpenAlex](https://openalex.org/W7196961442) · Table 1 | With Qwen2.5-7B-Instruct, mean accuracy across seven columns was 72.05% solo, 76.91% with five initial answers and majority vote, 73.77% with two decentralized debate rounds. | Compare discussion against the same initial answers before communication. Short-answer voting is different from accepting a code change. |
| [Consensus Without Verification v1](https://arxiv.org/abs/2612.20577v1) · [OpenAlex](https://openalex.org/W7252450312) · Tables 1 and 3 | Over six datasets, the change from initial majority to final debate averaged −0.45 points for Qwen2.5-7B and +7.73 for Qwen3-14B. The paper also compares selective debate to a compute-matched majority. | A recent preprint with model-dependent results. Preserve a counterexample to the blanket claim that debate always hurts. Report both corrections and regressions. |
| [Why Do Multi-Agent LLM Systems Fail? v3](https://arxiv.org/abs/2503.13657v3) · [OpenAlex](https://openalex.org/W7196981818) · Figs. 1 and 4 | The authors derive 14 failure modes. The illustrated 210-trace subset assigns 41.8% of labels to system design, 36.9% to misalignment and 21.3% to verification. | Use the categories for diagnosis. The figure covers the first 30 traces per system. Its distribution is no prior for MEDJED. |
| [Agentless v2](https://arxiv.org/abs/2407.01489v2) · [OpenAlex](https://openalex.org/W4411449940) · §3.3, implementation, Table 1 | SWE-bench Lite with GPT-4o resolved 96/300 at reported mean inference cost $0.70. The method samples 40 patches and 40 reproduction tests per issue. | A simple staged workflow is a useful control. Its multiple samples illustrate why counting named agents misses compute. Today's prices and models differ. |

### Source checks on GitHub

The links below pin source retrieved by commit. They demonstrate behavior and have no independent benchmark weight. In particular the CAID code and paper belong to the same project.

| Project | Specific observation | What to test locally |
| --- | --- | --- |
| [mini-SWE-agent](https://github.com/SWE-agent/mini-swe-agent/blob/eea7bc9f9c5eed05a176203c4eb8734c95d26e1e/src/minisweagent/agents/default.py#L130-L155) | Checks call, cost and elapsed limits before the next query. Updates cost after the response. | Use a strong bounded solo baseline. Pre-call checks alone can overshoot by one call. |
| [OpenAI Agents SDK example](https://github.com/openai/openai-agents-python/blob/9df823344a055f074ff9758cf97e3887b0f0c586/examples/agent_patterns/parallelization.py#L28-L57) | Gathers three translations from the same agent in one trace and invokes a separate picker. | This is repeated sampling plus selection, four runs in total. Measure picker errors and its cost separately from coverage of different sources. |
| [LangGraph runner](https://github.com/langchain-ai/langgraph/blob/b792412387b682fae4e5468f39e197d6bafccd52/libs/langgraph/langgraph/pregel/_runner.py#L208-L231), [error handling](https://github.com/langchain-ai/langgraph/blob/b792412387b682fae4e5468f39e197d6bafccd52/libs/langgraph/langgraph/pregel/_runner.py#L588-L617) and [write order](https://github.com/langchain-ai/langgraph/blob/b792412387b682fae4e5468f39e197d6bafccd52/libs/langgraph/langgraph/pregel/_algo.py#L240-L258) | Handles one task directly under specific conditions, records cancellation and error writes, and sorts task paths before applying updates. | Shuffle completion order for identical inputs. The accepted document and record of gaps should be stable. Deterministic ordering cannot settle conflicting facts. |
| [CAID worktrees](https://github.com/JiayiGeng/CAID/blob/f364d9e95727c2e2ba3dbf23f2d6de52c5f3d5fa/core/subagent.py#L488-L509), [completion and merge](https://github.com/JiayiGeng/CAID/blob/f364d9e95727c2e2ba3dbf23f2d6de52c5f3d5fa/core/subagent.py#L547-L637) and [final tests](https://github.com/JiayiGeng/CAID/blob/f364d9e95727c2e2ba3dbf23f2d6de52c5f3d5fa/run_infer.py#L496-L507) | An onboarding path creates a worktree at a base commit. The coordinator handles completions and merge conflicts. Commit0 runs final tests separately. | Separate “worker finished”, “change integrated” and “integrated tests passed”. Two individually valid changes may violate a shared contract. |
