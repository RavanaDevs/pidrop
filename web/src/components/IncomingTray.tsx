import { AnimatePresence, motion } from 'motion/react'
import { useState } from 'react'
import { contentUrl } from '../lib/api'
import { formatBytes, summarizeItems } from '../lib/format'
import { combinedProgress, isActive } from '../lib/progress'
import type { Transfer } from '../lib/types'
import { useLive } from '../state/live'
import { FileIcon, TextIcon } from './icons'
import { Button, ProgressBar } from './ui'

function previewImage(t: Transfer) {
  return t.items.find((it) => it.mime.startsWith('image/') && it.mime !== 'image/svg+xml')
}

/** A thumbnail that falls back to an icon, for example for HEIC photos outside Safari. */
function Thumb({ t, itemId }: { t: Transfer; itemId?: string }) {
  const [failed, setFailed] = useState(false)
  if (itemId && !failed) {
    return (
      <img
        src={contentUrl(itemId, true)}
        alt=""
        onError={() => setFailed(true)}
        className="size-14 shrink-0 rounded-xl object-cover"
      />
    )
  }
  return (
    <span className="grid size-14 shrink-0 place-items-center rounded-xl bg-blue-50 text-blue-600 dark:bg-blue-950 dark:text-blue-300">
      {t.kind === 'text' ? <TextIcon /> : <FileIcon />}
    </span>
  )
}

/**
 * Drops on their way to this device or waiting to be opened. It only
 * appears when there is something to collect, so Home stays calm.
 */
export function IncomingTray({
  transfers,
  nameOf,
  onOpen,
}: {
  transfers: Transfer[]
  nameOf: (id: string) => string
  onOpen: (id: string) => void
}) {
  const progress = useLive((s) => s.progress)
  const pending = transfers.filter((t) => isActive(t) || t.status === 'ready' || t.status === 'awaiting_accept')

  return (
    <div className="flex flex-col gap-2">
      <AnimatePresence initial={false}>
        {pending.map((t) => {
          const arriving = isActive(t)
          const review = t.status === 'awaiting_accept'
          const img = !arriving && !review ? previewImage(t) : undefined
          const title = t.kind === 'text' ? (t.text ?? '').slice(0, 60) || 'Text' : summarizeItems(t.items)
          return (
            <motion.div
              key={t.id}
              layout
              initial={{ opacity: 0, y: -12 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, height: 0, marginBottom: -8 }}
              transition={{ type: 'spring', stiffness: 380, damping: 30 }}
              className="flex items-center gap-3 rounded-2xl bg-white p-3 shadow-sm ring-1 ring-black/5 dark:bg-neutral-900 dark:ring-white/10"
            >
              <Thumb t={t} itemId={img?.id} />
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">{title}</div>
                <div className="truncate text-sm text-neutral-500">
                  {arriving ? `${nameOf(t.from)} is sending` : review ? `${nameOf(t.from)} (guest) wants to send` : `From ${nameOf(t.from)}`}
                  {t.kind === 'files' && ` · ${formatBytes(t.totalBytes)}`}
                </div>
                {arriving && (
                  <div className="mt-1.5">
                    <ProgressBar value={combinedProgress([t], progress).value} />
                  </div>
                )}
              </div>
              {!arriving && (
                <Button className="shrink-0" onClick={() => onOpen(t.id)}>
                  {review ? 'Review' : 'Open'}
                </Button>
              )}
            </motion.div>
          )
        })}
      </AnimatePresence>
    </div>
  )
}
