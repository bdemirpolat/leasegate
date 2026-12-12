import type { ReactNode } from 'react'
import styles from './CenteredCard.module.css'

type Props = {
  title: string
  /** Shown above the card, for example a login error. */
  alert?: ReactNode
  children: ReactNode
}

/** A single card in the middle of the page, for setup and login. */
export function CenteredCard({ title, alert, children }: Props) {
  return (
    <main className={styles.page}>
      <p className={styles.brand}>leasegate</p>
      {alert}
      <section className={styles.card} aria-labelledby="card-title">
        <h1 id="card-title" className={styles.title}>
          {title}
        </h1>
        {children}
      </section>
    </main>
  )
}
