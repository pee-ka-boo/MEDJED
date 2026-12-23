# corpus — what was absorbed from `research/`, and what was not

This directory holds **derived indexes plus one vendored corpus**. No advisory
text, no victim data, no images. Each index row is a fact plus a pointer into
the source tree. The one exception is `payloads/`, which reproduces the
`PayloadsAllTheThings` READMEs because that corpus is MIT and a model that lost
its technique memory can read the pages back from here.

Regenerate with:

```
cd kernel
go run ./cmd/medjed-absorb --source ../../../archive/research --out ../corpus
```

The output is deterministic apart from `manifest.json`'s `generated_at`, so a
diff between two runs shows only real changes in the source corpus.

Query it with `medjed intel --corpus <this dir> ...`, or the `medjed_intel` MCP
tool. Nothing is fetched at query time.

## Disposition

| Corpus | On disk | What it is | Verdict | Absorbed as |
|---|---|---|---|---|
| `PayloadsAllTheThings` | 28 MB | Payload/technique corpus, MIT, © 2019 Swissky | **vendor** | `techniques.jsonl` (45 rows: 44 technique pages plus `_template_vuln`) and `payloads/*.md` (46 files incl. LICENSE, 508 KB) |
| `CVE` (Threekiii/360CERT) | 3.7 MB | 326 Chinese advisories, 375 CVE ids | **index-only** | `cve-index.jsonl` — 375 rows, 281 primary (the advisory written for that CVE), 118 with a stated score |
| `Awesome-POC` | 1.7 GB | 1,139 reproduction documents, 568 CVE ids | **index-only** | `poc-index.jsonl` — 1,139 rows, 530 with CVE ids, **601 with a FOFA fingerprint query** |
| `Awesome-Laws` | 216 KB | Chinese cyber-law and standards citation index | **index-only** | `laws.jsonl` — 278 title/URL rows. No article text exists in the source, so none is claimed |
| `Vulnerability-Wiki` | 1.7 GB | Docsify deployment of the same PoC set | **exclude** | 1,124 of 1,138 content documents overlap `Awesome-POC` (1,125 of 1,139 including the README); ingesting both double-counts retrieval and skews ranking |
| `Wooyun` | 5.2 MB | PHP front-end only; the 88k-report database is an external tarball | **exclude** | Nothing to extract. The reports themselves contain real victim data |
| `Threekiii` | 27 MB | GitHub profile stub | **exclude** | No content |
| `Awesome-CTF` | 548 KB | Link list | **exclude** | No decision value |
| `Awesome-Redteam` | 66 MB | Link list | **exclude** | No decision value |
| `Awesome-AI-Redteam` | 168 KB | Link list | **exclude** | No decision value until the engine has an AI-target class |
| `binance-hack-2026-10-29` | 196 KB | Operator investigation | **methodology** | The claim/kill schema, distilled in `docs/notes/` and encoded in `internal/claim` |
| `colmo-audit` | 112 MB | Operator investigation | **methodology, not vendored** | Contains operator PII (LAN IPs, MACs, device tokens); only the method is reused |
| `cyber-research` | 3.4 MB | Three operator investigations | **methodology** | The attack-round ledger format, distilled in `docs/notes/` |

Text is 0.93% of the working tree (17.6 MB of 1.89 GB); 1.6 GB of the apparent
size is git packfiles. Ingesting trees instead of text is the mistake this
directory exists to avoid.

## Field reference

`cve-index.jsonl`

```json
{"cve":"CVE-2024-4577","title":"…","product":"PHP","severity":"高危","score":"9.8",
 "report_id":"B6-2024-…","published":"2024-06-…","primary":true,"source":"CVE/2024/…md"}
```

`primary` is false when the id is only mentioned in another CVE's advisory.
Consumers should prefer primary rows and treat the rest as cross-references.

`poc-index.jsonl`

```json
{"title":"Anchor CMS 0.12.7 CSRF CVE-2020-23342","cves":["CVE-2020-23342"],
 "category":"CMS漏洞","fofa_query":"\"Anchor CMS\" && body=\"themes/default/img/favicon.png\"",
 "code_fences":2,"source":"Awesome-POC/CMS漏洞/….md"}
```

`fofa_query` is the fingerprint the document ships. It is the cheapest
fingerprint→vulnerability bridge in the whole corpus, and it is why this index
is worth generating: nuclei templates cover the same ground, but this one is
already local and already paired with a reproduction document.

`techniques.jsonl`

```json
{"name":"Command Injection","title":"Command Injection","files":1,"code_fences":64,
 "source":"PayloadsAllTheThings/Command Injection"}
```

`medjed intel --technique "Command Injection" --full` returns the vendored page
from `payloads/command-injection.md`.

## Licensing, stated plainly

- `PayloadsAllTheThings` is MIT. Its READMEs are vendored under `payloads/`
  with the upstream `LICENSE` beside them; that directory is a derived work
  under the same licence.
- `CVE`, `Awesome-POC` and `Awesome-Laws` carry **no licence file**. Only facts
  (CVE ids, product names, URLs, fingerprint strings) and pointers are stored
  here. The documents themselves are never copied into this repository.
- PoC code referenced by these indexes has unknown or absent licensing and is
  sometimes malware. Fetch it at runtime, record what was fetched, never
  redistribute it.
