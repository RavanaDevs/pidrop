import { motion } from 'motion/react'

/** A ring that fills clockwise from the top as value goes from 0 to 1. */
export function ProgressRing({ value, className = '' }: { value: number; className?: string }) {
  const v = Math.max(0.001, Math.min(1, value))
  return (
    <svg viewBox="0 0 100 100" className={`-rotate-90 ${className}`} aria-hidden>
      <circle cx="50" cy="50" r="47" fill="none" strokeWidth="5" className="stroke-blue-600/15 dark:stroke-blue-400/20" />
      <motion.circle
        cx="50"
        cy="50"
        r="47"
        fill="none"
        strokeWidth="5"
        strokeLinecap="round"
        className="stroke-blue-600 dark:stroke-blue-400"
        initial={{ pathLength: 0 }}
        animate={{ pathLength: v }}
        transition={{ type: 'spring', stiffness: 90, damping: 20 }}
      />
    </svg>
  )
}
