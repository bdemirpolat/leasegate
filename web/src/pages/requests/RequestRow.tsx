import { Link } from 'react-router'
import { accessLabels } from '../../api/policies'
import { personName, type AccessRequest } from '../../api/requests'
import { Muted } from '../../components/Muted'
import { PersonLabel } from '../../components/PersonLabel'
import { Countdown, TimeAgo } from '../../components/Time'
import { Approvers } from './Approvers'
import styles from './RequestsPage.module.css'
import { StatusBadge } from './StatusBadge'

type Props = {
  request: AccessRequest
  /** Adds a column with who approved, for the history. */
  approvers?: boolean
}

export function RequestRow({ request: r, approvers }: Props) {
  return (
    <tr>
      <td>
        <strong>{r.cluster_name}</strong>
        <Muted>
          {r.query ? `One ${r.query.operation}` : accessLabels[r.access]} ·{' '}
          {r.resources.join(', ')}
          {!r.query && ` · ${r.minutes} min`}
        </Muted>
      </td>
      <td>
        <PersonLabel person={r.requester} />
      </td>
      {approvers && (
        <td>
          <Approvers approvals={r.approvals} />
        </td>
      )}
      <td>
        <StatusBadge status={r.status} />
        {r.status === 'active' && r.expires_at && (
          <Muted>
            <Countdown iso={r.expires_at} /> left
          </Muted>
        )}
      </td>
      <td>
        <TimeAgo iso={r.created_at} />
      </td>
      <td className={styles.open}>
        <Link
          to={`/requests/${r.id}`}
          aria-label={`Open request for ${r.cluster_name} by ${personName(r.requester)}`}
        >
          Open
        </Link>
      </td>
    </tr>
  )
}
