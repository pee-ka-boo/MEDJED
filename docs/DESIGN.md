# Design system

MEDJED uses one visual identity across the public website and the terminal UI: a calm blue accent on warm-paper light surfaces and blue-charcoal dark surfaces. Gold remains a decorative website/logo accent; it never carries status meaning. Consult seat colors identify the speaker, not the outcome.

## Core tokens

| Role | Website CSS | Terminal theme | Light | Dark |
| --- | --- | --- | --- | --- |
| Page background | `--bg` | terminal default | `#FBFAF7` | `#12161E` |
| Alternate surface | `--bg-alt` | surface alt | `#F6F3ED` | `#171C27` |
| Panel | `--panel` | surface | `#FFFFFF` | `#1C2330` |
| Raised/selected | `--raised` | surface raised | `#EEE5D2` | `#242B3A` |
| Text | `--ink` | `text` | `#343945` | `#E8E6E0` |
| Muted text | `--muted` | `inactive` | `#5D5A54` | `#B3ADA2` |
| Decorative rule | `--rule` | `promptBorder` | `#D9D4CA` | `#364052` |
| Control border | `--rule-strong` | `borderStrong` | `#857F74` | `#6F7C94` |
| Accent/focus | `--accent` | `accent` | `#345CAD` | `#7DA1DE` |
| Text on accent | `--on-accent` | `inverseText` | `#FFFFFF` | `#12161E` |
| Success | `--success` | `success` | `#2F6B50` | `#82B89D` |
| Warning | `--warning` | `warning` | `#805510` | `#D8B270` |
| Error | `--error` | `error` | `#A33A4A` | `#DA8A93` |
| Codex seat | `--seat-codex` | `consultCodex` | `#0B6E55` | `#3CC492` |
| Claude seat | `--seat-claude` | `consultClaude` | `#A3472A` | `#D97757` |
| Decorative gold | `--gold` | none | `#B08D4F` | `#D4B678` |

## Rules

- Blue carries brand, focus, links and selection. Terracotta is retired as an interactive accent to avoid colliding with the Claude seat color and error rose.
- Status colors use text labels and glyphs as well as color; color is never the only signal.
- Seat colors (Codex green, Claude orange) identify the speaker only; failures stay error-colored and use explicit status text.
- Website-only: gold decoration, imagery, shadows and hover motion. Terminal-only: user font/background, glyph status, dense layout and reverse-video selection.
- ANSI/16-color terminals cannot guarantee contrast; use theme mappings and always keep labels.

The website tokens live in `web/styles.css`; the terminal tokens live in the private MEDJED `bootstrap/scripts/tui/src/theme.ts`. The two tracks mirror this table manually because the public and private repositories stay separate.
