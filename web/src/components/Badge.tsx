import type { ReactNode } from 'react'
import styles from './Badge.module.css'

type Props = {
  muted?: boolean
  children: ReactNode
}

/** A short status or role after a name. */
export function Badge({ muted = false, children }: Props) {
  return (
    <span className={muted ? `${styles.badge} ${styles.muted}` : styles.badge}>
      {children}
    </span>
  )
}
