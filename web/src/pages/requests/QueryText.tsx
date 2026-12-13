import { Muted } from '../../components/Muted'
import styles from './Queries.module.css'

/** The arguments of a query, easy to read before an approval. */
export function QueryText({ text }: { text: string }) {
  // The server leaves the text out for an admin without history access.
  if (!text) return <Muted>You need history access to read this query.</Muted>
  return (
    <pre className={styles.text}>
      {JSON.stringify(JSON.parse(text), null, 2)}
    </pre>
  )
}
