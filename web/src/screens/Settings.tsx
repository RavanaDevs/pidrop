import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Button, PageHeader, Section } from '../components/ui'
import { api, ApiError } from '../lib/api'
import { detectPlatform, formatBytes } from '../lib/format'
import { useInstall } from '../lib/install'
import type { Device } from '../lib/types'
import { useLive } from '../state/live'
import { Guests, Notifications, Saving } from './SettingsM3'

function errorText(e: unknown) {
  return e instanceof ApiError ? e.message : 'That didn’t work. Try again.'
}

function Rename({ me }: { me: Device }) {
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)
  const [name, setName] = useState(me.name)
  const save = async (e: FormEvent) => {
    e.preventDefault()
    try {
      qc.setQueryData(['me'], await api.rename(name))
      toast({ title: 'Name saved' })
    } catch (err) {
      toast({ tone: 'error', title: errorText(err) })
    }
  }
  return (
    <form onSubmit={save} className="flex gap-2">
      <input
        value={name}
        maxLength={40}
        onChange={(e) => setName(e.target.value)}
        aria-label="Device name"
        className="min-h-11 min-w-0 flex-1 rounded-xl bg-neutral-100 px-3 outline-none focus:ring-2 focus:ring-blue-500 dark:bg-neutral-800"
      />
      <Button type="submit" disabled={!name.trim() || name.trim() === me.name}>
        Save
      </Button>
    </form>
  )
}

function Install() {
  const { installed, canPrompt, install } = useInstall()
  const platform = detectPlatform()
  if (installed) return <p>PiDrop is installed on this device.</p>
  if (canPrompt) {
    return (
      <div className="flex items-center justify-between gap-3">
        <p className="text-neutral-600 dark:text-neutral-400">Open PiDrop like an app, and find it in the share menu.</p>
        <Button onClick={() => void install()}>Install</Button>
      </div>
    )
  }
  if (platform === 'ios') {
    return (
      <p className="text-neutral-600 dark:text-neutral-400">
        In Safari, tap <b>Share</b>, then <b>Add to Home Screen</b>. Open PiDrop from the Home Screen and pair it there
        too: the Home Screen app keeps its own storage, separate from Safari’s.
      </p>
    )
  }
  if (platform === 'macos') {
    return (
      <p className="text-neutral-600 dark:text-neutral-400">
        In Chrome or Edge, use the install icon in the address bar. In Safari, choose <b>File › Add to Dock</b>.
      </p>
    )
  }
  return (
    <p className="text-neutral-600 dark:text-neutral-400">
      Open this page in Chrome or Edge and use the install icon in the address bar.
    </p>
  )
}

function Code({ children }: { children: string }) {
  return (
    <code className="rounded bg-neutral-100 px-1.5 py-0.5 text-[13px] break-all dark:bg-neutral-800">{children}</code>
  )
}

/** The steps to build the "Send to PiDrop" Shortcut, with this server's address filled in. */
function ShortcutSteps({ token }: { token: string }) {
  const origin = location.origin
  return (
    <ol className="mt-3 list-decimal space-y-2 pl-5 text-[15px] text-neutral-700 dark:text-neutral-300">
      <li>
        In the Shortcuts app, make a new shortcut called <b>Send to PiDrop</b>. In its details, turn on{' '}
        <b>Show in Share Sheet</b> (on a Mac, also <b>Use as Quick Action</b>) and let it receive Images, Files, URLs
        and Text.
      </li>
      <li>
        Add <b>Get Contents of URL</b> with <Code>{`${origin}/api/quick/targets`}</Code>. Under Headers, add{' '}
        <Code>Authorization</Code> set to <Code>{`Bearer ${token}`}</Code>.
      </li>
      <li>
        Add <b>Split Text</b> by New Lines, then <b>Choose from List</b>. This is the device picker.
      </li>
      <li>
        Add <b>Get Type of</b> Shortcut Input, then <b>If</b> with <i>Any</i> of: Type is <i>URL</i>, Type is{' '}
        <i>Text</i>.
      </li>
      <li>
        In both branches, add <b>Get Contents of URL</b> with <Code>{`${origin}/api/quick/send`}</Code>, method POST,
        the same Authorization header, and Request Body <i>Form</i> with <Code>to</Code> = Chosen Item. In the{' '}
        <i>If</i> branch add <Code>text</Code> = Shortcut Input; in <i>Otherwise</i> add <Code>file</Code> (type File) =
        Shortcut Input.
      </li>
      <li>
        After <i>End If</i>, add <b>Show Notification</b> with Contents of URL. It says what was sent, and where.
      </li>
    </ol>
  )
}

function Shortcut({ me }: { me: Device }) {
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)
  const [token, setToken] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState(false)

  const run = async (fn: () => Promise<void>) => {
    setBusy(true)
    try {
      await fn()
    } catch (e) {
      toast({ tone: 'error', title: errorText(e) })
    } finally {
      setBusy(false)
    }
  }
  const create = () =>
    run(async () => {
      const r = await api.createShortcut()
      setToken(r.token)
      setCopied(false)
      qc.setQueryData(['me'], { device: { ...me, hasShortcut: true } })
    })
  const turnOff = () =>
    run(async () => {
      await api.revokeShortcut()
      setToken(null)
      qc.setQueryData(['me'], { device: { ...me, hasShortcut: false } })
    })

  return (
    <div>
      <p className="text-neutral-600 dark:text-neutral-400">
        Send from the iPhone or Mac share sheet with a Shortcut. It signs in with its own token, which you can turn
        off here at any time.
      </p>
      {token ? (
        <div className="mt-4">
          <div className="rounded-xl bg-neutral-100 p-3 font-mono text-sm break-all dark:bg-neutral-800">{token}</div>
          <div className="mt-2 flex items-center justify-between gap-3">
            <p className="text-sm text-amber-700 dark:text-amber-400">Shown only once. Paste it into the Shortcut now.</p>
            <Button
              variant="secondary"
              className="shrink-0"
              onClick={() => void navigator.clipboard.writeText(token).then(() => setCopied(true))}
            >
              {copied ? 'Copied' : 'Copy'}
            </Button>
          </div>
          <ShortcutSteps token={token} />
        </div>
      ) : (
        <div className="mt-4 flex flex-wrap gap-2">
          <Button disabled={busy} onClick={() => void create()}>
            {me.hasShortcut ? 'Replace token' : 'Create Shortcut token'}
          </Button>
          {me.hasShortcut && (
            <Button variant="danger" disabled={busy} onClick={() => void turnOff()}>
              Turn off
            </Button>
          )}
        </div>
      )}
      {me.hasShortcut && !token && (
        <p className="mt-3 text-sm text-neutral-500">
          This device has a Shortcut token. Replacing it stops the old one; you then paste the new one into the
          Shortcut.
        </p>
      )}
    </div>
  )
}

function Server() {
  const health = useQuery({ queryKey: ['health'], queryFn: api.health, staleTime: 60_000 })
  const disk = health.data?.disk
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-[15px]">
      <dt className="text-neutral-500">Free space</dt>
      <dd className={disk?.low ? 'text-red-600 dark:text-red-400' : ''}>
        {disk ? `${formatBytes(disk.freeBytes)} of ${formatBytes(disk.totalBytes)} (${disk.freePercent}%)` : '…'}
      </dd>
      <dt className="text-neutral-500">Version</dt>
      <dd>{health.data?.version ?? '…'}</dd>
    </dl>
  )
}

export function Settings({ me, onBack, onAddDevice }: { me: Device; onBack: () => void; onAddDevice: () => void }) {
  const owner = me.role === 'owner'
  return (
    <div className="mx-auto max-w-2xl px-4 pt-[max(env(safe-area-inset-top),1.25rem)] pb-24">
      <PageHeader title="Settings" onBack={onBack} />
      <Section title="This device">
        <Rename me={me} />
      </Section>
      <Section title="Install">
        <Install />
      </Section>
      {owner && (
        <Section title="Notifications">
          <Notifications me={me} />
        </Section>
      )}
      {owner && (
        <Section title="Saving received files">
          <Saving />
        </Section>
      )}
      {owner && (
        <Section title="Guests">
          <Guests />
        </Section>
      )}
      {owner && (
        <Section title="Devices">
          <div className="flex items-center justify-between gap-3">
            <p className="text-neutral-600 dark:text-neutral-400">Pair a phone with a QR code, or a laptop with a code.</p>
            <Button variant="secondary" className="shrink-0" onClick={onAddDevice}>
              Add device
            </Button>
          </div>
        </Section>
      )}
      {owner && (
        <Section title="iPhone and Mac Shortcut">
          <Shortcut me={me} />
        </Section>
      )}
      <Section title="Server">
        <Server />
      </Section>
    </div>
  )
}
