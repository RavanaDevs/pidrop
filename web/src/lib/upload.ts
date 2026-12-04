import * as tus from 'tus-js-client'
import { useLive } from '../state/live'
import { api } from './api'
import type { Item, Transfer } from './types'

/** Uploads in flight, by transfer id, so a cancel can stop them. */
const active = new Map<string, { uploads: tus.Upload[]; cancelled: boolean }>()

/** Thrown when an upload stops because the drop was cancelled. */
export class CancelledError extends Error {
  constructor() {
    super('Cancelled')
  }
}

/**
 * Thrown when the browser can no longer read the file, for example because
 * it was moved or deleted mid-upload. Browsers report this like a network
 * error, so without a check the upload would retry forever.
 */
export class UnreadableFileError extends Error {
  constructor(name: string) {
    super(`“${name}” can’t be read any more. Pick it again to send it.`)
  }
}

/** Retries within one attempt; after these, we wait for the network and start over. */
const retryDelays = [0, 1000, 2000, 3000, 5000, 5000, 10000, 10000, 15000, 20000, 30000]

function statusOf(err: unknown): number {
  return (err as tus.DetailedError)?.originalResponse?.getStatus() ?? 0
}

/** The server's plain-language message from a failed tus request. */
export function uploadErrorMessage(err: unknown): string {
  if (err instanceof UnreadableFileError) return err.message
  const body = (err as tus.DetailedError)?.originalResponse?.getBody()
  try {
    const msg = (JSON.parse(body ?? '') as { error?: { message?: string } }).error?.message
    if (msg) return msg
  } catch {
    // Not a PiDrop error body.
  }
  return 'The upload stopped. Try sending it again.'
}

/** Resolves when the browser says it is back online, or after a while anyway. */
function waitForNetwork(ms = 10000): Promise<void> {
  return new Promise((resolve) => {
    const done = () => {
      clearTimeout(t)
      window.removeEventListener('online', done)
      resolve()
    }
    const t = setTimeout(done, ms)
    window.addEventListener('online', done)
  })
}

/**
 * Uploads one item with tus. The upload lives at /api/uploads/<item id>,
 * so it can always be resumed from the last byte the server saved. Network
 * failures never give up: when Wi-Fi drops, it waits and resumes.
 */
function uploadItem(transferId: string, item: Item, file: File): Promise<void> {
  const entry = active.get(transferId)
  let unreadable = false
  const probe = () =>
    file
      .slice(0, 1)
      .arrayBuffer()
      .then(
        () => {},
        () => {
          unreadable = true
        },
      )
  return new Promise((resolve, reject) => {
    const upload = new tus.Upload(file, {
      endpoint: '/api/uploads/',
      uploadUrl: `${location.origin}/api/uploads/${item.id}`,
      metadata: { item_id: item.id },
      headers: { 'X-PiDrop': '1' },
      retryDelays,
      storeFingerprintForResuming: false,
      // Unlike the default, keep retrying while the browser reports it is
      // offline: Wi-Fi dropping mid-upload is exactly the case to survive.
      onShouldRetry: (err) => {
        if (unreadable) return false
        void probe() // checked again on the next failure
        const s = statusOf(err)
        return s === 0 || s >= 500 || s === 409 || s === 423
      },
      onProgress: (sent) => useLive.getState().setProgress(transferId, item.id, sent),
      onSuccess: () => resolve(),
      onError: async (err) => {
        if (entry?.cancelled) return reject(new CancelledError())
        await probe()
        if (unreadable) return reject(new UnreadableFileError(file.name))
        const s = statusOf(err)
        if (s === 0 || s >= 500) {
          void waitForNetwork().then(() => (entry?.cancelled ? reject(new CancelledError()) : upload.start()))
          return
        }
        reject(s === 410 ? new CancelledError() : err)
      },
    })
    entry?.uploads.push(upload)
    upload.start()
  })
}

/** Creates a drop for the files and uploads them one after another. */
export async function sendFiles(to: string, files: File[], onCreated?: (t: Transfer) => void): Promise<Transfer> {
  const { transfer } = await api.sendFiles(
    to,
    files.map((f) => ({ name: f.name, size: f.size, mime: f.type })),
  )
  active.set(transfer.id, { uploads: [], cancelled: false })
  onCreated?.(transfer)
  try {
    for (let i = 0; i < transfer.items.length; i++) {
      await uploadItem(transfer.id, transfer.items[i], files[i])
    }
  } finally {
    active.delete(transfer.id)
  }
  return transfer
}

/** Stops local uploads for a drop (after it is cancelled on either side). */
export function stopUploads(transferId: string): void {
  const entry = active.get(transferId)
  if (!entry) return
  entry.cancelled = true
  for (const u of entry.uploads) void u.abort(false)
}

export function isUploading(transferId: string): boolean {
  return active.has(transferId)
}
