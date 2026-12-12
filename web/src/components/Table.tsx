import type { ReactNode } from 'react'
import styles from './Table.module.css'

type Props = {
  /** Column titles. An empty one is for a column of buttons. */
  columns: string[]
  /** The rows: <tr> elements. */
  children: ReactNode
}

export function Table({ columns, children }: Props) {
  return (
    <div className={styles.scroll}>
      <table className={styles.table}>
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c} scope="col">
                {c || <span className={styles.hidden}>Actions</span>}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  )
}
