import { createStore, del, entries, get, set, type UseStore } from 'idb-keyval'

/**
 * Hand-off from the service worker's share-target handler to the app.
 * Windows and Android POST shared files to /share; the service worker
 * stores them here and opens the app at /?share=<id>, which picks them up.
 * Files are kept in IndexedDB, which can store their bytes directly.
 */
export interface SharedPayload {
  id: string
  files: File[]
  text: string
  createdAt: number
}

let store: UseStore | undefined
const db = () => (store ??= createStore('pidrop-share', 'shares'))

const maxAge = 24 * 60 * 60 * 1000

/** How a payload is stored: names kept beside the bytes, so no engine can drop them. */
interface Stored {
  id: string
  files: { blob: Blob; name: string; type: string; lastModified: number }[]
  text: string
  createdAt: number
}

export async function saveShare(p: SharedPayload): Promise<void> {
  const stored: Stored = {
    ...p,
    files: p.files.map((f) => ({ blob: f, name: f.name, type: f.type, lastModified: f.lastModified })),
  }
  await set(p.id, stored, db())
  // Drop hand-offs that were never picked up.
  for (const [key, value] of await entries<string, Stored>(db())) {
    if (p.createdAt - value.createdAt > maxAge) await del(key, db())
  }
}

export async function takeShare(id: string): Promise<SharedPayload | undefined> {
  const s = await get<Stored>(id, db())
  if (!s) return undefined
  return {
    ...s,
    files: s.files.map((f) => new File([f.blob], f.name, { type: f.type, lastModified: f.lastModified })),
  }
}

export function dropShare(id: string): Promise<void> {
  return del(id, db())
}

/**
 * Joins what a share sheet sends. Android often repeats the link inside
 * the text, and some apps send a title that is just the page name, so
 * the link wins when it is already part of the text.
 */
export function shareText(f: { title?: string | null; text?: string | null; url?: string | null }): string {
  const title = f.title?.trim() ?? ''
  const text = f.text?.trim() ?? ''
  const url = f.url?.trim() ?? ''
  const parts: string[] = []
  if (text) parts.push(text)
  if (url && !text.includes(url)) parts.push(url)
  if (parts.length === 0 && title) parts.push(title)
  return parts.join('\n')
}
