import type { Device, PairRequest, Platform, Transfer } from './types'

/** An error with a message written for the person using PiDrop. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

export const offlineMessage = "Can't reach PiDrop. Check that you're on your home Wi-Fi."

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { 'X-PiDrop': '1' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
    })
  } catch {
    throw new ApiError(0, 'offline', offlineMessage)
  }
  if (res.status === 204) return undefined as T
  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    // Not JSON: a proxy error page, for example.
  }
  if (!res.ok) {
    const err = (data as { error?: { code: string; message: string } } | null)?.error
    throw new ApiError(res.status, err?.code ?? 'unavailable', err?.message ?? offlineMessage)
  }
  return data as T
}

export interface NewItem {
  name: string
  size: number
  mime: string
}

export const api = {
  me: () => request<{ device: Device }>('GET', '/api/devices/me'),
  devices: () => request<{ devices: Device[]; me: string }>('GET', '/api/devices'),
  rename: (name: string) => request<{ device: Device }>('PATCH', '/api/devices/me', { name }),
  revoke: (id: string) => request<void>('DELETE', `/api/devices/${id}`),
  createShortcut: () => request<{ token: string }>('POST', '/api/devices/me/shortcut'),
  revokeShortcut: () => request<void>('DELETE', '/api/devices/me/shortcut'),
  visibility: () => request<{ until: number }>('GET', '/api/visibility'),
  setVisibility: (open: boolean) => request<{ until: number }>('POST', '/api/visibility', { open }),
  joinGuest: (name: string, platform: Platform) =>
    request<{ device: Device }>('POST', '/api/guests', { name, platform }),
  pushKey: () => request<{ key: string }>('GET', '/api/push/key'),
  pushSubscribe: (sub: PushSubscriptionJSON) => request<void>('POST', '/api/push/subscribe', sub),
  pushUnsubscribe: () => request<void>('DELETE', '/api/push/subscribe'),
  health: () =>
    request<{ version: string; disk?: { freeBytes: number; totalBytes: number; freePercent: number; low: boolean } }>(
      'GET',
      '/healthz',
    ),

  claimSetup: (token: string, name: string, platform: Platform) =>
    request<{ device: Device }>('POST', '/api/setup/claim', { token, name, platform }),
  requestPair: (name: string, platform: Platform) =>
    request<{ id: string; code: string; expiresAt: number }>('POST', '/api/pair/requests', { name, platform }),
  pollPair: (id: string) =>
    request<{ status: 'pending' | 'approved' | 'denied' | 'expired' | 'claimed'; device?: Device }>(
      'GET',
      `/api/pair/requests/${id}`,
    ),
  pendingPairs: () => request<{ requests: PairRequest[] }>('GET', '/api/pair/requests'),
  decidePair: (id: string, approve: boolean) =>
    request<void>('POST', `/api/pair/requests/${id}/${approve ? 'approve' : 'deny'}`),
  createInvite: () => request<{ url: string; expiresAt: number }>('POST', '/api/pair/invites'),
  claimInvite: (token: string, name: string, platform: Platform) =>
    request<{ device: Device }>('POST', '/api/pair/invites/claim', { token, name, platform }),

  sendFiles: (to: string, items: NewItem[]) =>
    request<{ transfer: Transfer }>('POST', '/api/transfers', { to, kind: 'files', items }),
  sendText: (to: string, text: string) =>
    request<{ transfer: Transfer }>('POST', '/api/transfers', { to, kind: 'text', text }),
  transfer: (id: string) => request<{ transfer: Transfer }>('GET', `/api/transfers/${id}`),
  transfers: (box: 'inbox' | 'sent') => request<{ transfers: Transfer[] }>('GET', `/api/transfers?box=${box}`),
  delivered: (id: string) => request<void>('POST', `/api/transfers/${id}/delivered`),
  accept: (id: string) => request<void>('POST', `/api/transfers/${id}/accept`),
  decline: (id: string) => request<void>('POST', `/api/transfers/${id}/decline`),
  removeTransfer: (id: string) => request<void>('DELETE', `/api/transfers/${id}`),
}

export function contentUrl(itemId: string, inline = false): string {
  return `/api/items/${itemId}/content${inline ? '?inline=1' : ''}`
}
