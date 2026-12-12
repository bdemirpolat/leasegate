import type { ReactNode } from 'react'
import styles from './Page.module.css'

type Props = {
  title: ReactNode
  /** Buttons on the right of the title. */
  actions?: ReactNode
  /** Narrow pages are for forms. */
  narrow?: boolean
  children: ReactNode
}

/** The content of one page inside the layout. */
export function Page({ title, actions, narrow = false, children }: Props) {
  return (
    <main className={narrow ? `${styles.page} ${styles.narrow}` : styles.page}>
      <div className={styles.head}>
        <h1 className={styles.title}>{title}</h1>
        {actions}
      </div>
      {children}
    </main>
  )
}

/** A white box with a border. */
export function Panel({ children }: { children: ReactNode }) {
  return <section className={styles.panel}>{children}</section>
}
