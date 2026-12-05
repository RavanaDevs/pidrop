import { create } from 'zustand'
import type { Device, PairRequest } from '../lib/types'

export interface Toast {
  id: number
  /** Groups a toast with what it is about, such as a transfer id. */
  key?: string
  title: string
  body?: string
  tone?: 'info' | 'error'
  action?: { label: string; run: () => void }
}

interface LiveState {
  /** Every paired device with its online state, from the WebSocket. */
  devices: Device[]
  connected: boolean
  /** Upload progress: transfer id → item id → bytes on the server. */
  progress: Record<string, Record<string, number>>
  /** Devices asking to join, shown on owner devices. */
  pairRequests: PairRequest[]
  toasts: Toast[]
  /** Devices that just finished receiving our bytes: show a check mark. */
  sentFlash: Record<string, number>
  /** When "Everyone for 10 minutes" ends; 0 when closed. */
  visibleUntil: number

  setDevices: (devices: Device[]) => void
  setConnected: (connected: boolean) => void
  setProgress: (transferId: string, itemId: string, bytes: number) => void
  clearProgress: (transferId: string) => void
  setPairRequests: (requests: PairRequest[]) => void
  addPairRequest: (request: PairRequest) => void
  removePairRequest: (id: string) => void
  toast: (toast: Omit<Toast, 'id'>) => void
  dismiss: (id: number) => void
  dismissKey: (key: string) => void
  flashSent: (deviceId: string) => void
  setVisibleUntil: (until: number) => void
}

let nextToast = 1

/**
 * When to drop a pairing request from the screen. Clamped, so a device whose
 * clock disagrees with the server's neither hides it at once nor keeps it
 * long after the server has expired it (2 minutes).
 */
function expiryDelay(expiresAt: number): number {
  return Math.min(Math.max(expiresAt - Date.now(), 5000), 120_000)
}

export const useLive = create<LiveState>()((set, get) => ({
  devices: [],
  connected: false,
  progress: {},
  pairRequests: [],
  toasts: [],
  sentFlash: {},
  visibleUntil: 0,

  setDevices: (devices) => set({ devices }),
  setConnected: (connected) => set({ connected }),
  setProgress: (transferId, itemId, bytes) =>
    set((s) => ({ progress: { ...s.progress, [transferId]: { ...s.progress[transferId], [itemId]: bytes } } })),
  clearProgress: (transferId) =>
    set((s) => {
      const progress = { ...s.progress }
      delete progress[transferId]
      return { progress }
    }),
  setPairRequests: (pairRequests) => {
    set({ pairRequests })
    for (const r of pairRequests) setTimeout(() => get().removePairRequest(r.id), expiryDelay(r.expiresAt))
  },
  addPairRequest: (r) => {
    set((s) => ({ pairRequests: [...s.pairRequests.filter((p) => p.id !== r.id), r] }))
    setTimeout(() => get().removePairRequest(r.id), expiryDelay(r.expiresAt))
  },
  removePairRequest: (id) => set((s) => ({ pairRequests: s.pairRequests.filter((p) => p.id !== id) })),
  toast: (t) => {
    const id = nextToast++
    set((s) => ({ toasts: [...s.toasts.slice(-3), { ...t, id }] }))
    setTimeout(() => set((s) => ({ toasts: s.toasts.filter((x) => x.id !== id) })), t.action ? 12000 : 5000)
  },
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
  dismissKey: (key) => set((s) => ({ toasts: s.toasts.filter((t) => t.key !== key) })),
  setVisibleUntil: (visibleUntil) => set({ visibleUntil }),
  flashSent: (deviceId) => {
    const at = Date.now()
    set((s) => ({ sentFlash: { ...s.sentFlash, [deviceId]: at } }))
    setTimeout(() => {
      if (get().sentFlash[deviceId] !== at) return
      const sentFlash = { ...get().sentFlash }
      delete sentFlash[deviceId]
      set({ sentFlash })
    }, 2200)
  },
}))
