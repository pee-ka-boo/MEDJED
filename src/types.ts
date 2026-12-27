// Shared types for the scheduler, provider adapters, demo and terminal.

/** Token usage reported by a worker. Counts may be partial when a provider fails. */
export interface Usage {
  input?: number
  output?: number
  units?: number
  window?: 'peak' | 'idle'
  hit?: number
}

/** A worker reply before the scheduler checks it. */
export interface WorkerReply {
  text: string
  truncated?: boolean
  usage?: Usage
}

/** A reply validated by a provider adapter. */
export interface ParsedAnswer {
  text: string
  truncated: boolean
  usage?: Usage
}

export type Worker = ((prompt: string, signal: AbortSignal) => WorkerReply | Promise<WorkerReply>) & {
  validatePrompt?: (prompt: string) => void
}

export interface Question {
  id: string
  prompt: string
  revision?: string
  dependsOn?: readonly string[]
  expect?: string
  group?: string
  name?: string
  optional?: boolean
}

/** A validated question with normalized prerequisites. */
export interface Task extends Omit<Question, 'dependsOn'> {
  dependsOn: readonly string[]
}

export interface RowEvent {
  id: string
  status: string
  name?: string
  group?: string
  error?: string
  reusedFrom?: string
  optional?: boolean
}

export interface ResultRow extends RowEvent {
  ok: boolean
  complete: boolean
  verified: boolean | null
  report?: string
  truncated?: boolean
}

export interface BatchUsage {
  priced: number
  unpriced: number
  peakUnits: number
  idleUnits: number
  calls: number
  reused: number
  peak: number
  input: number
  output: number
  unknown: number
}

export interface BatchResult {
  ok: boolean
  complete: boolean
  verified: boolean
  elapsedMs: number
  usage: BatchUsage
  results: ResultRow[]
}

export interface RunOptions {
  concurrency?: number
  maxCalls?: number
  timeout?: number
  signal?: AbortSignal
  onChange?: (row: RowEvent) => void
}

/** Return a parsed JSON value as a record; non-objects become an empty record. */
export function asRecord(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null ? (value as Record<string, unknown>) : {}
}
