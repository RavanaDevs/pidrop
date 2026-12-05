export type Platform = 'windows' | 'macos' | 'android' | 'ios' | 'other'

export interface Device {
  id: string
  name: string
  platform: Platform
  role: 'owner' | 'guest'
  online: boolean
  lastSeenAt?: number
  createdAt: number
  /** Only on this device's own view of itself. */
  hasShortcut?: boolean
  hasPush?: boolean
  /** Guests only: when the guest identity ends. */
  expiresAt?: number
}

export interface Item {
  id: string
  name: string
  mime: string
  size: number
  received: number
  complete: boolean
}

export type TransferStatus =
  | 'created'
  | 'uploading'
  | 'ready'
  | 'delivered'
  | 'cancelled'
  | 'expired'
  | 'awaiting_accept'
  | 'declined'

export interface Transfer {
  id: string
  from: string
  to: string
  kind: 'files' | 'text'
  text?: string
  status: TransferStatus
  needsAccept: boolean
  totalBytes: number
  createdAt: number
  readyAt?: number
  deliveredAt?: number
  expiresAt: number
  filesAvailable: boolean
  cancelledBy?: string
  items: Item[]
}

export interface PairRequest {
  id: string
  name: string
  platform: Platform
  code: string
  expiresAt: number
}
