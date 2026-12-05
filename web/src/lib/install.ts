import { useSyncExternalStore } from 'react'

/** Chrome and Edge's install prompt, which they offer before installing. */
interface InstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

let deferred: InstallPromptEvent | null = null
let installedNow = false
const listeners = new Set<() => void>()
const notify = () => listeners.forEach((l) => l())

// Listen from the moment this module loads: the event fires early, once.
if (typeof window !== 'undefined') {
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault()
    deferred = e as InstallPromptEvent
    notify()
  })
  window.addEventListener('appinstalled', () => {
    deferred = null
    installedNow = true
    notify()
  })
}

/** True when PiDrop runs as an installed app rather than in a browser tab. */
export function isStandalone(): boolean {
  return (
    window.matchMedia('(display-mode: standalone)').matches ||
    (navigator as Navigator & { standalone?: boolean }).standalone === true
  )
}

interface InstallState {
  installed: boolean
  canPrompt: boolean
}

let snapshot: InstallState = { installed: false, canPrompt: false }
function read(): InstallState {
  const next = { installed: installedNow || isStandalone(), canPrompt: deferred !== null }
  if (next.installed !== snapshot.installed || next.canPrompt !== snapshot.canPrompt) snapshot = next
  return snapshot
}

export function useInstall(): InstallState & { install: () => Promise<void> } {
  const state = useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    read,
  )
  return {
    ...state,
    install: async () => {
      if (!deferred) return
      await deferred.prompt()
      await deferred.userChoice
      deferred = null
      notify()
    },
  }
}
