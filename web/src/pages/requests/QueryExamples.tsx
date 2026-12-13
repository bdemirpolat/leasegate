import type { Operation } from '../../api/requests'
import { Button } from '../../components/Button'
import { queryExamples } from '../../lib/queryExamples'
import styles from './QueryExamples.module.css'

type Props = {
  operations: Operation[]
  onUse: (operation: Operation, text: string) => void
}

/** Ready queries to start from, for the operations the policy allows. */
export function QueryExamples({ operations, onUse }: Props) {
  return (
    <details className={styles.examples}>
      <summary>Examples: filter, sort, limit, distinct, group…</summary>
      <ul>
        {queryExamples
          .filter((e) => operations.includes(e.operation))
          .map((e) => (
            <li key={e.title}>
              <div className={styles.head}>
                <span>
                  {e.title} <span className={styles.op}>{e.operation}</span>
                </span>
                <Button
                  variant="secondary"
                  aria-label={`Use the example: ${e.title}`}
                  onClick={() =>
                    onUse(e.operation, JSON.stringify(e.args, null, 2))
                  }
                >
                  Use
                </Button>
              </div>
              <code>{JSON.stringify(e.args)}</code>
            </li>
          ))}
      </ul>
    </details>
  )
}
