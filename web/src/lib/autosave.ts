import { createStore, del, get, set, type UseStore } from 'idb-keyval'
import { api, contentUrl } from './api'
import { detectPlatform } from './format'
import type { Transfer } from './types'

/**
 * Auto-save on Chrome and Edge computers: received files go straight into
 * a folder the person picked once (a PiDrop folder in Downloads, say).
 * The folder handle lives in IndexedDB; the browser may ask again for
 * permission after a restart, which needs a tap.
 */

let store: UseStore | undefined
const db = () => (store ??= createStore('pidrop-settings', 'kv'))
const key = 'saveFolder'

export function autoSaveSupported(): boolean {
  const p = detectPlatform()
  return typeof window !== 'undefined' && typeof window.showDirectoryPicker === 'function' && p !== 'ios' && p !== 'android'
}

export function getFolder(): Promise<FileSystemDirectoryHandle | undefined> {
  return get<FileSystemDirectoryHandle>(key, db())
}

export async function chooseFolder(): Promise<FileSystemDirectoryHandle | undefined> {
  if (!window.showDirectoryPicker) return undefined
  const dir = await window.showDirectoryPicker({ id: 'pidrop', mode: 'readwrite', startIn: 'downloads' })
  await set(key, dir, db())
  return dir
}

export function forgetFolder(): Promise<void> {
  return del(key, db())
}

/** The folder permission now; with ask, prompts (only from a tap). */
export async function folderPermission(dir: FileSystemDirectoryHandle, ask = false): Promise<PermissionState> {
  let state = await dir.queryPermission({ mode: 'readwrite' })
  if (state !== 'granted' && ask) state = await dir.requestPermission({ mode: 'readwrite' })
  return state
}

/** "photo.jpg", then "photo (2).jpg", "photo (3).jpg", ... */
export function numberedName(name: string, n: number): string {
  if (n <= 1) return name
  const dot = name.lastIndexOf('.')
  return dot > 0 ? `${name.slice(0, dot)} (${n})${name.slice(dot)}` : `${name} (${n})`
}

async function freeName(dir: FileSystemDirectoryHandle, name: string): Promise<string> {
  for (let n = 1; n < 10000; n++) {
    const candidate = numberedName(name, n)
    try {
      await dir.getFileHandle(candidate)
    } catch {
      return candidate // not there yet
    }
  }
  throw new Error('No free file name')
}

/**
 * Writes every file of a drop into the folder, never overwriting an
 * existing file, then tells the sender it was delivered. A file is only
 * visible in the folder once it has fully arrived.
 */
export async function saveToFolder(t: Transfer, dir: FileSystemDirectoryHandle): Promise<string[]> {
  const names: string[] = []
  for (const item of t.items) {
    const res = await fetch(contentUrl(item.id))
    if (!res.ok || !res.body) throw new Error(`Download failed: ${res.status}`)
    const name = await freeName(dir, item.name)
    const file = await dir.getFileHandle(name, { create: true })
    await res.body.pipeTo(await file.createWritable())
    names.push(name)
  }
  if (t.status === 'ready') await api.delivered(t.id)
  return names
}
