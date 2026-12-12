import type { ReactNode } from 'react'
import styles from './Form.module.css'

type Props = {
  onSubmit: () => void
  children: ReactNode
}

export function Form({ onSubmit, children }: Props) {
  return (
    <form
      className={styles.form}
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit()
      }}
    >
      {children}
    </form>
  )
}

/** Buttons side by side, at the end of a form or in a row. */
export function FormButtons({ children }: { children: ReactNode }) {
  return <div className={styles.buttons}>{children}</div>
}
