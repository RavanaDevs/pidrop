import QRCode from 'qrcode'
import { useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../lib/api'
import { Button, Sheet } from './ui'

/** A single-use QR invite for phones, and directions for laptops. */
export function AddDevice({ onClose }: { onClose: () => void }) {
  const [invite, setInvite] = useState<{ url: string; qr: string } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    api
      .createInvite()
      .then(async (inv) => setInvite({ url: inv.url, qr: await QRCode.toDataURL(inv.url, { margin: 1, width: 480 }) }))
      .catch((e: unknown) => setError(e instanceof ApiError ? e.message : 'Could not create an invite.'))
  }, [])

  const copy = async () => {
    if (!invite) return
    await navigator.clipboard.writeText(invite.url)
    setCopied(true)
  }

  return (
    <Sheet label="Add a device" onClose={onClose}>
      <h2 className="text-xl font-semibold">Add a device</h2>

      <h3 className="mt-5 font-medium">Phone</h3>
      <p className="text-neutral-600 dark:text-neutral-400">Scan this with the phone’s camera. It works once, for 10 minutes.</p>
      <div className="my-4 grid place-items-center">
        {invite ? (
          <img src={invite.qr} alt="QR code to join PiDrop" className="size-60 rounded-xl bg-white p-2" />
        ) : (
          <div className="grid size-60 place-items-center rounded-xl bg-neutral-100 text-sm text-neutral-500 dark:bg-neutral-800">
            {error ?? 'Creating invite'}
          </div>
        )}
      </div>

      <h3 className="font-medium">Laptop</h3>
      <p className="text-neutral-600 dark:text-neutral-400">
        Open <span className="font-medium text-neutral-900 dark:text-neutral-100">{location.host}</span> on it. It shows
        a 4-digit code, and you allow it here.
      </p>

      <div className="mt-6 grid grid-cols-2 gap-3">
        <Button variant="secondary" disabled={!invite} onClick={copy}>
          {copied ? 'Link copied' : 'Copy invite link'}
        </Button>
        <Button onClick={onClose}>Done</Button>
      </div>
    </Sheet>
  )
}
