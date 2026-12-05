import { TransferList } from '../components/TransferList'
import { PageHeader } from '../components/ui'

/** Drops from the last 7 days, sent and received. */
export function History({ onBack, nameOf }: { onBack: () => void; nameOf: (id: string) => string }) {
  return (
    <div className="mx-auto max-w-2xl px-4 pt-[max(env(safe-area-inset-top),1.25rem)] pb-24">
      <PageHeader title="History" onBack={onBack} />
      <p className="mt-2 px-1 text-sm text-neutral-500">
        The last 7 days. Files stay on the server for 24 hours after they arrive.
      </p>
      <TransferList box="inbox" nameOf={nameOf} />
      <TransferList box="sent" nameOf={nameOf} />
    </div>
  )
}
