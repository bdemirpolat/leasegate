import { personName, type Query } from '../../api/requests'
import { plural } from '../../lib/plural'

/** What became of a query, in one line. */
export function queryOutcome(q: Query): string {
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
