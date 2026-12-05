import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useCallback, useEffect, useState } from 'react'
import { AddDevice } from '../components/AddDevice'
import { ApproveSheet } from '../components/ApproveSheet'
import { PreviewSheet } from '../components/PreviewSheet'
import { ReviewSheet } from '../components/ReviewSheet'
import { ShareSheet, TextSheet } from '../components/SendSheets'
import { useAutoSave } from '../hooks/useAutoSave'
import { api } from '../lib/api'
import { formatBytes, summarizeItems } from '../lib/format'
import { dropShare, takeShare, type SharedPayload } from '../lib/share'
import { chime } from '../lib/sound'
import type { Device, PairRequest, Transfer } from '../lib/types'
import { stopUploads } from '../lib/upload'
import { connectLive } from '../lib/ws'
import { useLive } from '../state/live'
import { History } from './History'
import { Home } from './Home'
import { Settings } from './Settings'

type Page = 'home' | 'history' | 'settings'

/** Page state that the system Back button (Android, browser) returns from. */
function usePage(): [Page, (p: Page) => void] {
  const [page, setPage] = useState<Page>('home')
  useEffect(() => {
    const onPop = () => setPage('home')
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const go = useCallback((p: Page) => {
    if (p === 'home') {
      if ((history.state as { pidrop?: string } | null)?.pidrop) history.back()
      else setPage('home')
      return
    }
    history.pushState({ pidrop: p }, '')
    setPage(p)
  }, [])
  return [page, go]
}

interface LiveContext {
  meId: string
  owner: boolean
  qc: QueryClient
  open: (transferId: string) => void
  /** Saves a ready drop into the chosen folder; false if the person should open it. */
  autoSave: (t: Transfer) => Promise<boolean>
  /** Runs after every (re)connect, to catch up on what arrived meanwhile. */
  onConnected: () => void
}

function handleLive(type: string, data: unknown, c: LiveContext) {
  const live = useLive.getState()
  const refresh = () => void c.qc.invalidateQueries({ queryKey: ['transfers'] })
  const nameOf = (id: string) => live.devices.find((d) => d.id === id)?.name ?? 'another device'

  switch (type) {
    case 'connected':
      refresh()
      if (c.owner) api.pendingPairs().then((r) => live.setPairRequests(r.requests), () => {})
      c.onConnected()
      break
    case 'visibility':
      live.setVisibleUntil((data as { until: number }).until)
      break
    case 'presence':
      live.setDevices((data as { devices: Device[] }).devices)
      break
    case 'transfer.offer':
    case 'transfer.expired':
      refresh()
      break
    case 'transfer.progress': {
      const p = data as { transferId: string; itemId: string; bytes: number }
      live.setProgress(p.transferId, p.itemId, p.bytes)
      break
    }
    case 'transfer.ready': {
      const t = (data as { transfer: Transfer }).transfer
      refresh()
      if (t.from === c.meId) {
        live.flashSent(t.to)
        chime('sent')
      }
      if (t.to === c.meId) {
        chime('received')
        if (t.status === 'awaiting_accept') {
          live.toast({
            key: t.id,
            title: `${nameOf(t.from)} (guest) wants to send you ${t.kind === 'text' ? 'a message' : summarizeItems(t.items)}`,
            action: { label: 'Review', run: () => c.open(t.id) },
          })
          break
        }
        const showOpen = () =>
          live.toast({
            key: t.id,
            title: t.kind === 'text' ? `Text from ${nameOf(t.from)}` : summarizeItems(t.items),
            body: t.kind === 'text' ? t.text?.slice(0, 80) : `From ${nameOf(t.from)} · ${formatBytes(t.totalBytes)}`,
            action: { label: 'Open', run: () => c.open(t.id) },
          })
        void c.autoSave(t).then((handled) => !handled && showOpen(), showOpen)
      }
      break
    }
    case 'transfer.accepted':
    case 'transfer.declined': {
      const id = (data as { transferId: string }).transferId
      const sent = c.qc.getQueryData<Transfer[]>(['transfers', 'sent'])?.find((t) => t.id === id)
      refresh()
      if (sent && sent.from === c.meId) {
        live.toast({
          title: `${nameOf(sent.to)} ${type === 'transfer.accepted' ? 'accepted' : 'declined'} your ${sent.kind === 'text' ? 'message' : 'drop'}`,
        })
      }
      break
    }
    case 'transfer.delivered': {
      const id = (data as { transferId: string }).transferId
      const sent = c.qc.getQueryData<Transfer[]>(['transfers', 'sent'])?.find((t) => t.id === id)
      refresh()
      if (sent && sent.from === c.meId) live.toast({ title: `Delivered to ${nameOf(sent.to)}` })
      break
    }
    case 'transfer.cancelled': {
      const { transferId, by } = data as { transferId: string; by: string }
      stopUploads(transferId)
      live.clearProgress(transferId)
      refresh()
      if (by !== c.meId) {
        live.toast({
          title: by === 'system' ? 'A transfer stalled and was cancelled.' : `${nameOf(by)} cancelled a transfer.`,
        })
      }
      break
    }
    case 'pair.request':
      live.addPairRequest(data as PairRequest)
      break
    case 'pair.resolved':
      live.removePairRequest((data as { id: string }).id)
      break
  }
}

// Pages slide in. There is no exit step: the old page goes at once, so a
// page change can never wait on an animation.
const pageMotion = {
  initial: { opacity: 0, x: 24 },
  animate: { opacity: 1, x: 0 },
  transition: { type: 'spring', stiffness: 500, damping: 40 },
} as const

/** A paired device's app: live connection, pages, and sheets. */
export function Main({
  me,
  onUnpaired,
  shareId,
  openId,
}: {
  me: Device
  onUnpaired: () => void
  shareId: string | null
  /** A drop to open at start, from a tapped notification (/?open=<id>). */
  openId: string | null
}) {
  const qc = useQueryClient()
  const devices = useLive((s) => s.devices)
  const toast = useLive((s) => s.toast)
  const [page, go] = usePage()
  // A tapped notification opens its drop straight away (/?open=<id>).
  const [previewId, setPreviewId] = useState<string | null>(openId)
  const [adding, setAdding] = useState(false)
  const [typing, setTyping] = useState(false)
  const [share, setShare] = useState<SharedPayload | null>(null)
  const dismissKey = useLive((s) => s.dismissKey)
  const open = useCallback(
    (id: string) => {
      dismissKey(id)
      setPreviewId(id)
    },
    [dismissKey],
  )

  const seed = useQuery({ queryKey: ['devices'], queryFn: api.devices })
  useEffect(() => {
    if (seed.data && useLive.getState().devices.length === 0) useLive.getState().setDevices(seed.data.devices)
  }, [seed.data])

  const meId = me.id
  const owner = me.role === 'owner'
  const autoSave = useAutoSave()

  // After a (re)connect, save anything that arrived while this device was
  // away: the "closed laptop saves when it opens" case.
  const onConnected = useCallback(() => {
    void qc
      .fetchQuery({ queryKey: ['transfers', 'inbox'], queryFn: () => api.transfers('inbox').then((r) => r.transfers) })
      .then(async (list) => {
        for (const t of list) {
          if (t.to === meId && t.status === 'ready' && t.kind === 'files') await autoSave(t)
        }
      }, () => {})
  }, [qc, meId, autoSave])

  useEffect(
    () =>
      connectLive(
        (type, data) => handleLive(type, data, { meId, owner, qc, open, autoSave, onConnected }),
        onUnpaired,
      ),
    [meId, owner, qc, onUnpaired, open, autoSave, onConnected],
  )

  useEffect(() => {
    if (openId) history.replaceState(null, '', '/')
  }, [openId])
  // A tapped notification while PiDrop is already open: the service worker says which drop.
  useEffect(() => {
    if (!('serviceWorker' in navigator)) return
    const onMessage = (e: MessageEvent) => {
      const m = e.data as { type?: string; transferId?: string } | null
      if (m?.type === 'open' && m.transferId) open(m.transferId)
    }
    navigator.serviceWorker.addEventListener('message', onMessage)
    return () => navigator.serviceWorker.removeEventListener('message', onMessage)
  }, [open])

  // Files or text handed over by the share menu (see sw.ts).
  useEffect(() => {
    if (!shareId) return
    history.replaceState(null, '', '/')
    if (shareId === 'failed' || shareId === 'unavailable') {
      toast({
        tone: 'error',
        title: shareId === 'unavailable' ? 'Open PiDrop once, then share again.' : 'That share didn’t come through.',
      })
      return
    }
    void takeShare(shareId).then((p) => p && setShare(p))
  }, [shareId, toast])

  const inbox = useQuery({ queryKey: ['transfers', 'inbox'], queryFn: () => api.transfers('inbox').then((r) => r.transfers) })
  const sent = useQuery({ queryKey: ['transfers', 'sent'], queryFn: () => api.transfers('sent').then((r) => r.transfers) })
  const cached = previewId ? inbox.data?.find((t) => t.id === previewId) : undefined
  const fetched = useQuery({
    queryKey: ['transfer', previewId],
    queryFn: () => api.transfer(previewId ?? '').then((r) => r.transfer),
    enabled: previewId !== null && cached === undefined,
  })
  const preview = previewId ? (cached ?? fetched.data) : undefined

  const nameOf = (id: string) => devices.find((d) => d.id === id)?.name ?? 'a removed device'
  const others = devices.filter((d) => d.id !== me.id)

  return (
    <>
      <motion.div key={page} {...pageMotion} initial={page === 'home' ? false : pageMotion.initial}>
          {page === 'home' && (
            <Home
              me={me}
              others={others}
              inbox={inbox.data ?? []}
              sent={sent.data ?? []}
              nameOf={nameOf}
              onOpen={open}
              onText={() => setTyping(true)}
              onAdd={() => setAdding(true)}
              onHistory={() => go('history')}
              onSettings={() => go('settings')}
            />
          )}
          {page === 'history' && <History onBack={() => go('home')} nameOf={nameOf} />}
          {page === 'settings' && <Settings me={me} onBack={() => go('home')} onAddDevice={() => setAdding(true)} />}
      </motion.div>

      {preview && preview.status === 'awaiting_accept' && preview.to === me.id && (
        <ReviewSheet
          transfer={preview}
          fromName={nameOf(preview.from)}
          onClose={() => {
            setPreviewId(null)
            void qc.invalidateQueries({ queryKey: ['transfers'] })
          }}
          onAccepted={(t) => {
            // Show it as ready at once, then save it or keep it open to Save.
            qc.setQueryData<Transfer[]>(['transfers', 'inbox'], (list) => list?.map((x) => (x.id === t.id ? t : x)))
            qc.setQueryData(['transfer', t.id], t)
            void autoSave(t).then((saved) => saved && setPreviewId(null))
          }}
        />
      )}
      {preview && preview.status !== 'awaiting_accept' && (
        <PreviewSheet transfer={preview} fromName={nameOf(preview.from)} onClose={() => setPreviewId(null)} />
      )}
      {typing && <TextSheet devices={others} onClose={() => setTyping(false)} />}
      {share && (
        <ShareSheet
          payload={share}
          devices={others}
          onClose={() => {
            void dropShare(share.id)
            setShare(null)
          }}
        />
      )}
      {adding && <AddDevice onClose={() => setAdding(false)} />}
      {owner && <ApproveSheet />}
    </>
  )
}
