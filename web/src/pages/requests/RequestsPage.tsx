import { Link, useSearchParams } from 'react-router'
import { accessLabels } from '../../api/policies'
import {
  personName,
  useRequests,
  type AccessRequest,
  type RequestView,
} from '../../api/requests'
import { Button } from '../../components/Button'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { Countdown, TimeAgo } from '../../components/Time'
import styles from './RequestsPage.module.css'
import { StatusBadge } from './StatusBadge'

const empty: Record<RequestView, string> = {
  mine: 'You have no requests yet.',
  approve: 'Nothing waits for your approval.',
  all: 'Nobody has asked for access yet.',
}

/** The home page: own requests, requests to approve, and all for managers. */
export function RequestsPage({ manages }: { manages: boolean }) {
  const [params] = useSearchParams()
  const asked = params.get('view')
  const view: RequestView =
    asked === 'approve' || (asked === 'all' && manages) ? asked : 'mine'
  const list = useRequests(view)
  const waiting = useRequests('approve').data?.length ?? 0

  const tab = (to: RequestView, label: string) => (
    <Link
      to={to === 'mine' ? '/' : `/?view=${to}`}
      className={styles.tab}
      aria-current={view === to ? 'page' : undefined}
    >
      {label}
    </Link>
  )
  return (
    <Page
      title="Requests"
      actions={<Button to="/requests/new">Ask for access</Button>}
    >
      <nav className={styles.tabs} aria-label="Request lists">
        {tab('mine', 'My requests')}
        {tab('approve', waiting > 0 ? `To approve (${waiting})` : 'To approve')}
        {manages && tab('all', 'All requests')}
      </nav>
      <Loaded query={list} empty={empty[view]}>
        {(requests) => (
          <Table columns={['Request', 'Requested by', 'Status', 'Asked', '']}>
            {requests.map((r) => (
              <Row key={r.id} request={r} />
            ))}
          </Table>
        )}
      </Loaded>
    </Page>
  )
}

function Row({ request: r }: { request: AccessRequest }) {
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
      <td>{personName(r.requester)}</td>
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
