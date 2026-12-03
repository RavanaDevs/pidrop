import { useLive } from '../state/live'

export function Toasts() {
  const toasts = useLive((s) => s.toasts)
  const dismiss = useLive((s) => s.dismiss)
  return (
    <div
      className="pointer-events-none fixed inset-x-0 bottom-0 z-50 flex flex-col items-center gap-2 p-4 pb-[max(env(safe-area-inset-bottom),1rem)]"
      aria-live="polite"
    >
      {toasts.map((t) => (
        <div
          key={t.id}
          className={`pointer-events-auto flex w-full max-w-md items-center gap-3 rounded-2xl px-4 py-3 shadow-lg ring-1 ${
            t.tone === 'error'
              ? 'bg-red-50 text-red-900 ring-red-200 dark:bg-red-950 dark:text-red-100 dark:ring-red-900'
              : 'bg-white text-neutral-900 ring-black/5 dark:bg-neutral-800 dark:text-neutral-100 dark:ring-white/10'
          }`}
        >
          <div className="min-w-0 flex-1">
            <div className="truncate font-medium">{t.title}</div>
            {t.body && <div className="text-sm opacity-75">{t.body}</div>}
          </div>
          {t.action && (
            <button
              type="button"
              className="min-h-11 rounded-full px-3 font-medium text-blue-600 dark:text-blue-400"
              onClick={() => {
                t.action?.run()
                dismiss(t.id)
              }}
            >
              {t.action.label}
            </button>
          )}
          <button
            type="button"
            aria-label="Dismiss"
            className="grid size-11 place-items-center rounded-full opacity-60 hover:opacity-100"
            onClick={() => dismiss(t.id)}
          >
            ✕
          </button>
        </div>
      ))}
    </div>
  )
}
