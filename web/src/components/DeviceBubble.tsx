import { useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useRef, useState, type DragEvent } from 'react'
import { useSend } from '../hooks/useSend'
import { api } from '../lib/api'
import { combinedProgress, isActive } from '../lib/progress'
import type { Device, Transfer } from '../lib/types'
import { stopUploads } from '../lib/upload'
import { useLive } from '../state/live'
import { CheckIcon, PlatformIcon } from './icons'
import { ProgressRing } from './ProgressRing'

const spring = { type: 'spring', stiffness: 420, damping: 26 } as const

/**
 * Another device as a round bubble. Drop files on it, or tap it to pick
 * files. A ring fills while bytes go up; a check mark shows when they
 * have all arrived.
 */
export function DeviceBubble({ device, outgoing }: { device: Device; outgoing: Transfer[] }) {
  const [over, setOver] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const send = useSend()
  const qc = useQueryClient()
  const progress = useLive((s) => s.progress)
  const justSent = useLive((s) => s.sentFlash[device.id] !== undefined)

  const sending = outgoing.filter(isActive)
  const waiting = outgoing.some((t) => t.status === 'ready')
  const { value } = combinedProgress(sending, progress)

  let status = device.online ? 'Online' : 'Asleep · will receive later'
  if (device.role === 'guest') status = device.online ? 'Guest · online' : 'Guest · away'
  if (sending.length > 0) status = `Sending · ${Math.floor(value * 100)}%`
  else if (waiting && !device.online) status = `Waiting for ${device.name}`

  const cancel = async () => {
    for (const t of sending) {
      stopUploads(t.id)
      await api.removeTransfer(t.id).catch(() => {})
      useLive.getState().clearProgress(t.id)
    }
    void qc.invalidateQueries({ queryKey: ['transfers'] })
  }

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    void send.files(device, Array.from(e.dataTransfer.files))
  }

  return (
    <motion.div
      layout
      initial={{ opacity: 0, scale: 0.6 }}
      animate={{ opacity: 1, scale: 1 }}
      exit={{ opacity: 0, scale: 0.6 }}
      transition={spring}
      className="flex w-28 flex-col items-center text-center"
      onDragOver={(e) => {
        if (!e.dataTransfer.types.includes('Files')) return
        e.preventDefault()
        e.dataTransfer.dropEffect = 'copy'
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false)
      }}
      onDrop={onDrop}
    >
      <motion.button
        type="button"
        aria-label={`Send files to ${device.name}`}
        onClick={() => input.current?.click()}
        animate={{ scale: over ? 1.12 : 1 }}
        whileTap={{ scale: 0.94 }}
        transition={spring}
        className={`relative grid size-24 place-items-center rounded-full transition-colors focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-blue-500 ${
          device.online
            ? 'bg-gradient-to-br from-blue-500 to-indigo-600 text-white shadow-lg shadow-blue-600/25'
            : 'bg-neutral-200 text-neutral-500 dark:bg-neutral-800 dark:text-neutral-400'
        } ${over ? 'ring-4 ring-blue-400/50' : ''}`}
      >
        <PlatformIcon platform={device.platform} className="size-10" />
        {sending.length > 0 && <ProgressRing value={value} className="pointer-events-none absolute -inset-2" />}
        <AnimatePresence>
          {justSent && (
            <motion.span
              key="done"
              initial={{ opacity: 0, scale: 0.4 }}
              animate={{ opacity: 1, scale: 1 }}
              exit={{ opacity: 0, scale: 0.8 }}
              transition={spring}
              className="absolute inset-0 grid place-items-center rounded-full bg-green-500 text-white"
            >
              <CheckIcon className="size-11" />
            </motion.span>
          )}
        </AnimatePresence>
        <span
          className={`absolute right-1 bottom-1 size-4 rounded-full ring-[3px] ring-neutral-50 dark:ring-neutral-950 ${
            device.online ? 'bg-green-500' : 'bg-neutral-400'
          }`}
        />
      </motion.button>
      <div className="mt-3 w-full truncate font-medium">{device.name}</div>
      <div className={`text-xs ${sending.length ? 'text-blue-600 dark:text-blue-400' : 'text-neutral-500'}`}>{status}</div>
      {sending.length > 0 && (
        <button
          type="button"
          onClick={() => void cancel()}
          className="min-h-11 px-3 text-sm text-red-600 dark:text-red-400"
        >
          Cancel
        </button>
      )}
      <input
        ref={input}
        type="file"
        multiple
        hidden
        onChange={(e) => {
          void send.files(device, Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
    </motion.div>
  )
}

/** The "add a device" bubble, shown to owner devices. */
export function AddBubble({ onClick }: { onClick: () => void }) {
  return (
    <motion.div layout className="flex w-28 flex-col items-center text-center" transition={spring}>
      <motion.button
        type="button"
        onClick={onClick}
        whileTap={{ scale: 0.94 }}
        transition={spring}
        aria-label="Add a device"
        className="grid size-24 place-items-center rounded-full border-2 border-dashed border-neutral-300 text-neutral-400 hover:border-blue-400 hover:text-blue-500 dark:border-neutral-700"
      >
        <span className="text-4xl leading-none font-light">+</span>
      </motion.button>
      <div className="mt-3 font-medium text-neutral-500">Add device</div>
    </motion.div>
  )
}
