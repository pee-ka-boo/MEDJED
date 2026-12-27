// Adapted from dsh-TUI. See licenses/dsh-TUI.txt.
// The wordmark is six rows high. Half blocks smooth the bowls
// of the two Ds without relying on a particular font or an image protocol.
const glyphs = {
  M: ['██▄   ▄██', '███▄ ▄███', '██ ▀█▀ ██', '██     ██', '██     ██', '██     ██'],
  E: ['███████', '██     ', '██████ ', '██     ', '██     ', '███████'],
  D: ['██████▄ ', '██   ▀██', '██    ██', '██    ██', '██   ▄██', '██████▀ '],
  J: ['  █████', '     ██', '     ██', '     ██', '██   ██', ' ▀███▀ '],
}
const rows = glyphs.M.map((m, i) => [
  [m, glyphs.E[i], glyphs.D[i]].join('  '),
  [glyphs.J[i], glyphs.E[i], glyphs.D[i]].join('  '),
])
const width = rows[0].join('  ').length

export function wordmark(columns: number): string[][] {
  return columns >= width + 4 ? rows : [['M E D', 'J E D']]
}

export const CHAT_MIN_COLUMNS = 64
export const PANEL_MIN_COLUMNS = 28
export const DIVIDER_COLUMNS = 1

/** Chat fraction of the content width for the fixed MEDJED split. */
export const DEFAULT_RATIO = 0.68

/** Smallest content width at which a split keeps both sides usable. */
export function canSplit(columns: number): boolean {
  return columns >= CHAT_MIN_COLUMNS + PANEL_MIN_COLUMNS + DIVIDER_COLUMNS
}

export function split(columns: number, open: boolean): { chat: number; panel: number } {
  if (!open || !canSplit(columns)) return { chat: columns, panel: 0 }
  const chat = Math.min(columns - PANEL_MIN_COLUMNS - DIVIDER_COLUMNS,
    Math.max(CHAT_MIN_COLUMNS, Math.floor(columns * DEFAULT_RATIO)))
  return { chat, panel: columns - chat - DIVIDER_COLUMNS }
}

export function isLiveSubagentStatus(status: string): boolean {
  return status === 'starting' || status === 'running'
}

export function isTerminalSubagentStatus(status: string): boolean {
  return status === 'completed' || status === 'failed' || status === 'cancelled'
}

export function isSidebarSubagentVisible(subagent: { status: string; error?: string }): boolean {
  if (subagent.status === 'failed') return Boolean(subagent.error)
  return isLiveSubagentStatus(subagent.status) || subagent.status === 'queued'
}
