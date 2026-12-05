import { useState } from 'react'
import { useSend } from '../hooks/useSend'
import { formatBytes } from '../lib/format'
import type { SharedPayload } from '../lib/share'
import type { Device } from '../lib/types'
import { DevicePicker } from './DevicePicker'
import { FileIcon } from './icons'
import { Sheet } from './ui'

/** Type or paste text, then tap the device to send it to. */
export function TextSheet({ devices, onClose }: { devices: Device[]; onClose: () => void }) {
  const [text, setText] = useState('')
  const send = useSend()
  return (
    <Sheet label="Send text or a link" onClose={onClose}>
      <h2 className="text-xl font-semibold">Send text or a link</h2>
      <textarea
        autoFocus
        rows={4}
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder="Paste a link or type a note"
        className="mt-4 w-full resize-y rounded-xl bg-neutral-100 p-3 text-[17px] outline-none focus:ring-2 focus:ring-blue-500 dark:bg-neutral-800"
      />
      <p className="mt-4 mb-3 text-sm font-medium text-neutral-500">Send to</p>
      <DevicePicker
        devices={devices}
        disabled={!text.trim()}
        onPick={async (d) => {
          if (await send.text(d, text)) onClose()
        }}
      />
    </Sheet>
  )
}

// Thumbnails for shared images, made once per file and kept for the page's life.
const thumbs = new WeakMap<File, string>()
function thumbOf(f: File): string {
  let url = thumbs.get(f)
  if (!url) {
    url = URL.createObjectURL(f)
    thumbs.set(f, url)
  }
  return url
}

/**
 * The "Send to…" sheet the share menu opens on Windows and Android. The
 * person only picks a device; progress then shows on its bubble.
 */
export function ShareSheet({
  payload,
  devices,
  onClose,
}: {
  payload: SharedPayload
  devices: Device[]
  onClose: () => void
}) {
  const send = useSend()
  const { files, text } = payload
  const total = files.reduce((n, f) => n + f.size, 0)
  const images = files.filter((f) => f.type.startsWith('image/'))

  const pick = (d: Device) => {
    onClose()
    if (files.length > 0) void send.files(d, files)
    else void send.text(d, text)
  }

  return (
    <Sheet label="Send to" onClose={onClose}>
      <h2 className="text-xl font-semibold">Send to…</h2>
      <div className="mt-3 mb-5">
        {files.length > 0 ? (
          <>
            {images.length > 0 && (
              <div className="mb-2 flex gap-2 overflow-x-auto">
                {images.slice(0, 8).map((f, i) => (
                  <img key={i} src={thumbOf(f)} alt={f.name} className="size-16 shrink-0 rounded-lg object-cover" />
                ))}
              </div>
            )}
            <p className="flex items-center gap-2 text-neutral-600 dark:text-neutral-400">
              <FileIcon className="size-5 shrink-0" />
              <span className="truncate">
                {files.length === 1 ? files[0].name : `${files.length} files`} · {formatBytes(total)}
              </span>
            </p>
          </>
        ) : (
          <p className="line-clamp-4 rounded-xl bg-neutral-100 p-3 break-words dark:bg-neutral-800">{text}</p>
        )}
      </div>
      <DevicePicker devices={devices} onPick={pick} />
    </Sheet>
  )
}
