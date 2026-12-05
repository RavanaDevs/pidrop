import type { Transfer } from './types'

/** Bytes on the server for a drop, from live progress where we have it. */
export function sentBytes(t: Transfer, progress: Record<string, number> | undefined): number {
  return t.items.reduce((sum, it) => sum + (it.complete ? it.size : Math.max(progress?.[it.id] ?? 0, it.received)), 0)
}

/** Combined progress of several drops, from 0 to 1. */
export function combinedProgress(
  transfers: Transfer[],
  progress: Record<string, Record<string, number>>,
): { done: number; total: number; value: number } {
  let done = 0
  let total = 0
  for (const t of transfers) {
    done += sentBytes(t, progress[t.id])
    total += t.totalBytes
  }
  return { done, total, value: total > 0 ? done / total : 0 }
}

export function isActive(t: Transfer): boolean {
  return t.status === 'created' || t.status === 'uploading'
}
