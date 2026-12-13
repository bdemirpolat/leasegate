import styles from './Queries.module.css'

/** The arguments of a query, easy to read before an approval. */
export function QueryText({ text }: { text: string }) {
  return (
    <pre className={styles.text}>
      {JSON.stringify(JSON.parse(text), null, 2)}
    </pre>
  )
}
