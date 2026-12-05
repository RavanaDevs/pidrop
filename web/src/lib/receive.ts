import { api, contentUrl } from './api'
import { findLink } from './format'
import type { Transfer } from './types'

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

function download(url: string, name: string): void {
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  a.remove()
}

/**
 * Saves every file through the browser's downloads, then tells the sender.
 * Automatic saving to a chosen folder arrives in M3.
 */
export async function saveTransfer(t: Transfer): Promise<void> {
  for (const [i, item] of t.items.entries()) {
    if (i > 0) await sleep(400) // browsers drop downloads started in the same instant
    download(contentUrl(item.id), item.name)
  }
  if (t.status === 'ready') await api.delivered(t.id)
}

export async function copyText(t: Transfer): Promise<void> {
  await navigator.clipboard.writeText(t.text ?? '')
  if (t.status === 'ready') await api.delivered(t.id)
}

export async function openLink(t: Transfer): Promise<void> {
  const link = findLink(t.text ?? '')
  if (link) window.open(link, '_blank', 'noopener,noreferrer')
  if (t.status === 'ready') await api.delivered(t.id)
}
