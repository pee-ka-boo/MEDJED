# Design system

The website and public terminal UI share a blue accent, warm neutral surfaces and separate seat colors for Codex and Claude. The website tokens live in `web/styles.css`; the terminal uses ANSI 256-color approximations in `src/ui/terminal.ts`. Gold is decorative on the website and for the terminal prompt marker; it never carries status meaning.

## Website tokens

| Role | CSS token | Light | Dark |
| --- | --- | --- | --- |
| Page background | `--bg` | `#FBFAF7` | `#12161E` |
| Alternate surface | `--bg-alt` | `#F6F3ED` | `#171C27` |
| Panel | `--panel` | `#FFFFFF` | `#1C2330` |
| Raised/selected | `--raised` | `#EEE5D2` | `#242B3A` |
| Text | `--ink` | `#343945` | `#E8E6E0` |
| Muted text | `--muted` | `#5D5A54` | `#B3ADA2` |
| Decorative rule | `--rule` | `#D9D4CA` | `#364052` |
| Control border | `--rule-strong` | `#857F74` | `#6F7C94` |
| Accent/focus | `--accent` | `#345CAD` | `#7DA1DE` |
| Text on accent | `--on-accent` | `#FFFFFF` | `#12161E` |
| Success | `--success` | `#2F6B50` | `#82B89D` |
| Warning | `--warning` | `#805510` | `#D8B270` |
| Error | `--error` | `#A33A4A` | `#DA8A93` |
| Codex seat | `--seat-codex` | `#0B6E55` | `#3CC492` |
| Claude seat | `--seat-claude` | `#A3472A` | `#D97757` |
| Decorative gold | `--gold` | `#B08D4F` | `#D4B678` |

## Terminal colors

The public terminal does not paint a background and keeps the user's font. It uses:

- `1;38;5;25` for the blue accent (brand line and focus/selection emphasis).
- `38;5;179` for the decorative prompt marker.
- `38;5;245` for dim chrome and dividers.

Provider badges are text-only. ANSI/16-color terminals cannot guarantee contrast; labels always accompany color.

## Rules

- Blue carries brand, focus, links and selection on the website and accent emphasis in the terminal.
- Website consult cards use `--seat-codex` and `--seat-claude` borders to identify the speaker; seat colors never encode success or failure.
- Status uses text labels and glyphs as well as color; color is never the only signal.
- Gold is decorative only and never encodes status.
