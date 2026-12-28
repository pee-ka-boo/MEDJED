# Design system

The website and public terminal UI are **dark-only**. The website does not follow the OS color scheme. They share a blue accent, warm neutral surfaces and a restrained skirt-hem gold. The website tokens live in `web/styles.css`; the terminal uses ANSI 256-color approximations in `src/ui/terminal.ts`.

## Website tokens

| Role | CSS token | Dark |
| --- | --- | --- |
| Page background | `--bg` | `#12161E` |
| Alternate surface | `--bg-alt` | `#171C27` |
| Panel | `--panel` | `#1C2330` |
| Raised/selected | `--raised` | `#242B3A` |
| Text | `--ink` | `#E8E6E0` |
| Muted text | `--muted` | `#B3ADA2` |
| Faint text / baseline | `--faint` | `#8E97A8` |
| Decorative rule | `--rule` | `#364052` |
| Control border | `--rule-strong` | `#6B7A94` |
| Accent/links | `--accent` | `#7DA1DE` |
| Text on accent | `--on-accent` | `#12161E` |
| Success | `--success` | `#82B89D` |
| Warning | `--warning` | `#DA8A93` |
| Error | `--error` | `#DA8A93` |
| Brand gold | `--gold` | `#D4B678` |
| Brand gold hover | `--gold-hover` | `#E2C88F` |
| Code surface | `--code-bg` | `#0D1117` |
| Code text | `--code-ink` | `#E8E6E0` |

Checked contrast on the dark surfaces: ink is 14.5:1 on page background and 12.6:1 on panels; muted is 8.1:1 / 7.1:1; faint is 6.2:1 / 5.4:1; accent is 6.9:1 / 6.0:1; gold is 9.3:1 / 8.1:1. `--on-accent` on `--accent` is 6.9:1. White on gold is about 1.95:1 and is not used for text.

## Terminal colors

The public terminal does not paint a background and keeps the user's font. It uses:

- `1;38;5;25` for the blue accent (brand line and selection emphasis).
- `38;5;179` for the gold wordmark and decorative prompt marker.
- `38;5;245` for dim chrome and dividers.
- `38;5;110` for the blue agent-status dot (`●`) and `38;5;174` for the red failed marker (`×`); agent titles are bold white (`1;38;5;255`) with dim metadata, and agent rows paint no background.

Provider badges are text-only. ANSI/16-color terminals cannot guarantee contrast; labels always accompany color.

## Rules

- Blue carries brand, links and selection on the website and accent emphasis in the terminal.
- Focus rings use the brand gold so they stay visible around blue controls. The hero CTA is the one gold-filled control and uses ink text; gold is never a status fill.
- Body links are underlined as well as colored. The hero eyebrow is gold text on the page background (9.3:1); the primary button pairs the gold fill with `--on-accent` text (9.3:1), never white. Secondary buttons and form controls use `--rule-strong` for their boundary.
- Gold is restrained and never carries status: the hero eyebrow, the primary call to action, the wordmark and the terminal prompt marker. It is not mixed into navy surfaces and never pairs light text with a gold fill.
- The study's headline result (`48.4% less time`) is gold text on the panel; the baseline bar stays neutral so gold marks the result, not the reference.
- The architecture's checked box is gold with `--on-accent` text; dashed optional work stays neutral; numbers, labels and `-`/`+` markers carry meaning without color.
- Status uses text labels and glyphs as well as color; color is never the only signal.
- Agent rows use only two status colors: blue for normal work and red for failed/cancelled work. Consult seats use the same blue dot as local agents.
- README images retain light and dark logo variants for GitHub's own theme; the website itself loads only the dark variants.
