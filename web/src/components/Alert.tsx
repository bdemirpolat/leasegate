import type { ReactNode } from 'react'
import styles from './Alert.module.css'

type Props = {
  children: ReactNode
}

/** An error message, announced to screen readers. */
export function Alert({ children }: Props) {
  return (
    <div role="alert" className={styles.alert}>
      {children}
    </div>
  )
}
