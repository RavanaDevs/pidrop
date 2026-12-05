import { motion } from 'motion/react'
import type { Device } from '../lib/types'
import { PlatformIcon } from './icons'

/** A row of small device bubbles for sheets that ask "send to whom?". */
export function DevicePicker({
  devices,
  onPick,
  disabled = false,
}: {
  devices: Device[]
  onPick: (d: Device) => void
  disabled?: boolean
}) {
  if (devices.length === 0) {
    return <p className="text-neutral-500">No other devices are paired yet.</p>
  }
  return (
    <div className="flex flex-wrap gap-4">
      {devices.map((d) => (
        <motion.button
          key={d.id}
          type="button"
          aria-label={`Send to ${d.name}`}
          disabled={disabled}
          whileTap={{ scale: 0.92 }}
          onClick={() => onPick(d)}
          className="flex w-20 flex-col items-center gap-1.5 disabled:opacity-40"
        >
          <span
            className={`grid size-16 place-items-center rounded-full ${
              d.online
                ? 'bg-gradient-to-br from-blue-500 to-indigo-600 text-white'
                : 'bg-neutral-200 text-neutral-500 dark:bg-neutral-800'
            }`}
          >
            <PlatformIcon platform={d.platform} className="size-7" />
          </span>
          <span className="w-full truncate text-sm">{d.name}</span>
        </motion.button>
      ))}
    </div>
  )
}
