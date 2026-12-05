import { AnimatePresence } from 'motion/react'
import { AddBubble, DeviceBubble } from '../components/DeviceBubble'
import { ClockIcon, SlidersIcon, TextIcon } from '../components/icons'
import { IncomingTray } from '../components/IncomingTray'
import { Button, IconButton } from '../components/ui'
import { detectPlatform } from '../lib/format'
import { isActive } from '../lib/progress'
import type { Device, Transfer } from '../lib/types'
import { useLive } from '../state/live'

const touch = ['ios', 'android'].includes(detectPlatform())

/** The calm screen: this device's name, the other devices, and nothing else. */
export function Home({
  me,
  others,
  inbox,
  sent,
  nameOf,
  onOpen,
  onText,
  onAdd,
  onHistory,
  onSettings,
}: {
  me: Device
  others: Device[]
  inbox: Transfer[]
  sent: Transfer[]
  nameOf: (id: string) => string
  onOpen: (id: string) => void
  onText: () => void
  onAdd: () => void
  onHistory: () => void
  onSettings: () => void
}) {
  const connected = useLive((s) => s.connected)
  const owner = me.role === 'owner'

  return (
    <div className="mx-auto flex min-h-dvh max-w-3xl flex-col px-5 pt-[max(env(safe-area-inset-top),1.25rem)] pb-[max(env(safe-area-inset-bottom),1.5rem)]">
      <header className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="text-sm text-neutral-500">
            {owner
              ? 'This is'
              : `Guest${me.expiresAt ? ` until ${new Date(me.expiresAt).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}` : ''}`}
            {!connected && <span className="text-amber-600 dark:text-amber-400"> · reconnecting</span>}
          </div>
          <h1 className="truncate text-2xl font-bold tracking-tight">{me.name}</h1>
        </div>
        <div className="flex shrink-0 gap-1">
          <IconButton label="History" onClick={onHistory}>
            <ClockIcon />
          </IconButton>
          <IconButton label="Settings" onClick={onSettings}>
            <SlidersIcon />
          </IconButton>
        </div>
      </header>

      <div className="mt-5">
        <IncomingTray transfers={inbox} nameOf={nameOf} onOpen={onOpen} />
      </div>

      <main className="flex flex-1 flex-col items-center justify-center gap-8 py-10">
        <div className="flex flex-wrap justify-center gap-x-6 gap-y-8">
          <AnimatePresence>
            {others.map((d) => (
              <DeviceBubble
                key={d.id}
                device={d}
                outgoing={sent.filter((t) => t.to === d.id && (isActive(t) || t.status === 'ready'))}
              />
            ))}
          </AnimatePresence>
          {owner && <AddBubble onClick={onAdd} />}
        </div>
        <p className="max-w-xs text-center text-sm text-neutral-500">
          {others.length === 0
            ? owner
              ? 'Add your phone or laptop to start sending.'
              : 'No other devices are paired yet.'
            : touch
              ? 'Tap a device to send photos or files.'
              : 'Drop files on a device, or click it to choose files.'}
        </p>
      </main>

      {others.length > 0 && (
        <footer className="flex justify-center">
          <Button variant="secondary" onClick={onText} className="flex items-center gap-2">
            <TextIcon className="size-5" />
            Send text or a link
          </Button>
        </footer>
      )}
    </div>
  )
}
