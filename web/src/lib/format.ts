import type { Platform } from './types'

/** 2.4 GB, 512 MB, 3.1 kB, 120 bytes. Decimal units, as the OS shows them. */
export function formatBytes(n: number): string {
  if (n < 1000) return `${n} bytes`
  const units = ['kB', 'MB', 'GB', 'TB']
  let v = n
  let i = -1
  do {
    v /= 1000
    i++
  } while (v >= 1000 && i < units.length - 1)
  return `${v >= 100 || Number.isInteger(v) ? Math.round(v) : v.toFixed(1)} ${units[i]}`
}

interface NavigatorLike {
  userAgent: string
  maxTouchPoints?: number
}

/** Best guess at the OS, used to suggest a device name. */
export function detectPlatform(nav: NavigatorLike = navigator): Platform {
  const ua = nav.userAgent
  if (/iPhone|iPad|iPod/.test(ua)) return 'ios'
  // iPadOS reports itself as a Mac; a touch screen gives it away.
  if (/Macintosh/.test(ua) && (nav.maxTouchPoints ?? 0) > 1) return 'ios'
  if (/Android/.test(ua)) return 'android'
  if (/Macintosh|Mac OS X/.test(ua)) return 'macos'
  if (/Windows/.test(ua)) return 'windows'
  return 'other'
}

export function defaultDeviceName(p: Platform): string {
  return { ios: 'iPhone', android: 'Android phone', macos: 'Mac', windows: 'Windows PC', other: 'Computer' }[p]
}

export function platformIcon(p: Platform): string {
  return { ios: '📱', android: '📱', macos: '💻', windows: '💻', other: '🖥️' }[p]
}

/**
 * The first http(s) link in a piece of text, so the receiver can offer
 * Open. Trailing punctuation that usually ends a sentence is left out.
 */
export function findLink(text: string): string | null {
  for (const m of text.matchAll(/https?:\/\/[^\s<>"]+/gi)) {
    const candidate = m[0].replace(/[).,;:!?'\]]+$/, '')
    try {
      const u = new URL(candidate)
      if (u.protocol === 'http:' || u.protocol === 'https:') return u.href
    } catch {
      // not a URL after all; keep looking
    }
  }
  return null
}

/** "just now", "5 min ago", "3 h ago", "2 days ago". */
export function timeAgo(ms: number, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - ms) / 1000))
  if (s < 45) return 'just now'
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min ago`
  const h = Math.round(m / 60)
  if (h < 24) return `${h} h ago`
  const d = Math.round(h / 24)
  return `${d} day${d === 1 ? '' : 's'} ago`
}

export function summarizeItems(items: { name: string }[]): string {
  if (items.length === 0) return 'Nothing'
  if (items.length === 1) return items[0].name
  return `${items[0].name} and ${items.length - 1} more`
}
