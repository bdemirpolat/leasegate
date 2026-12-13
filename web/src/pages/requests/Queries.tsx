import { useState } from 'react'
import {
  personName,
  useApproveQuery,
  useQueries,
  useRejectQuery,
  type AccessRequest,
  type Query,
} from '../../api/requests'
import { Button } from '../../components/Button'
import { CodeField } from '../../components/CodeField'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { FormButtons } from '../../components/Form'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Panel } from '../../components/Page'
import { TimeAgo } from '../../components/Time'
import { plural } from '../../lib/plural'
import styles from './Queries.module.css'
import { QueryText } from './QueryText'

/** What ran through leasegate, and the writes of an agent that wait. */
export function Queries({ request: r }: { request: AccessRequest }) {
  const queries = useQueries(r.id)
  const reject = useRejectQuery(r.id)
  const [deciding, setDeciding] = useState<{
    query: Query
    approve: boolean
  }>()
  const close = () => setDeciding(undefined)

  return (
    <Panel>
      <h2>Queries</h2>
      <Loaded query={queries} empty="The agent has not sent a query yet.">
        {(list) => (
          <ul className={styles.list}>
            {list.map((q) => (
              <li key={q.id} className={styles.query}>
                <div>
                  <strong>
                    {q.operation} on {q.database}.{q.collection}
                  </strong>
                  <Muted>
                    {outcome(q)} · <TimeAgo iso={q.time} />
                  </Muted>
                </div>
                {!r.query && <QueryText text={q.text} />}
                {q.status === 'pending' && r.can_decide_queries && (
                  <FormButtons>
                    <Button
                      onClick={() => setDeciding({ query: q, approve: true })}
                    >
                      Approve and run
                    </Button>
                    <Button
                      variant="danger"
                      onClick={() => setDeciding({ query: q, approve: false })}
                    >
                      Reject
                    </Button>
                  </FormButtons>
                )}
              </li>
            ))}
          </ul>
        )}
      </Loaded>
      {deciding?.approve && (
        <ApproveQueryDialog
          request={r}
          query={deciding.query}
          onClose={close}
        />
      )}
      {deciding?.approve === false && (
        <ConfirmDialog
          title="Reject this write?"
          confirmLabel="Reject"
          change={reject}
          input={deciding.query.id}
          onClose={close}
        >
          <p>It will not run. The agent can see that it was rejected.</p>
        </ConfirmDialog>
      )}
    </Panel>
  )
}

function ApproveQueryDialog({
  request: r,
  query: q,
  onClose,
}: {
  request: AccessRequest
  query: Query
  onClose: () => void
}) {
  const approve = useApproveQuery(r.id)
  const [code, setCode] = useState('')
  const needsCode = r.steps.some((s) => s.require_code)
  return (
    <ConfirmDialog
      title="Run this write?"
      confirmLabel="Run"
      variant="primary"
      change={approve}
      input={{ query: q.id, code }}
      onError={() => setCode('')}
      onClose={onClose}
    >
      <p>
        <strong>{q.operation}</strong> on{' '}
        <strong>
          {q.database}.{q.collection}
        </strong>{' '}
        on <strong>{r.cluster_name}</strong>.{' '}
        <strong>{plural(q.matched, 'document')}</strong> matched when the agent
        asked. It runs now, once.
        {q.operation !== 'insertMany' &&
          ' Only those documents can change, also if more match now.'}
      </p>
      <QueryText text={q.text} />
      {needsCode && (
        <CodeField
          value={code}
          onChange={setCode}
          hint="From your authenticator app."
        />
      )}
    </ConfirmDialog>
  )
}

function outcome(q: Query): string {
  const by = q.decided_by ? ` by ${personName(q.decided_by)}` : ''
  switch (q.status) {
    case 'pending':
      return `Waits for approval, ${plural(q.matched, 'document')} matched`
    case 'running':
      return `Started${by}. If it stays like this, check the database.`
    case 'rejected':
      return `Rejected${by}`
    case 'failed':
      // Of one query only the requester gets the reason, with the result.
      return q.error ? `Failed: ${q.error}` : 'Failed'
    case 'done':
      return `Done${by ? `, approved${by}` : ''}: ${plural(q.documents, 'document')}`
  }
}
