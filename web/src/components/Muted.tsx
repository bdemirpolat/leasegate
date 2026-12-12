import type { ReactNode } from 'react'
import styles from './Muted.module.css'

/** Less important text, for example details or an empty list. */
export function Muted({ children }: { children: ReactNode }) {
  return <div className={styles.muted}>{children}</div>
}
