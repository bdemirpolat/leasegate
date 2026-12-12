import type { ReactNode } from 'react'
import styles from './InfoBox.module.css'

/** Explains to the user what something is and how it works. */
export function InfoBox({ children }: { children: ReactNode }) {
  return (
    <div role="note" className={styles.info}>
      <svg viewBox="0 0 16 16" className={styles.icon} aria-hidden="true">
        <circle cx="8" cy="8" r="7.25" />
        <path d="M8 7.25v4M8 4.75v.01" />
      </svg>
      <div className={styles.text}>{children}</div>
    </div>
  )
}
