import { Link, useSearchParams } from 'react-router'
import {
  useHistoryQueries,
  useHistoryRequests,
  type HistoryQuery,
} from '../../api/history'
import { personName } from '../../api/requests'
import { InfoBox } from '../../components/InfoBox'
import { Muted } from '../../components/Muted'
import { OlderPages } from '../../components/OlderPages'
import { Page } from '../../components/Page'
import { PersonLabel } from '../../components/PersonLabel'
import { Table } from '../../components/Table'
import { TimeAgo } from '../../components/Time'
import { Approvers } from './Approvers'
import { queryOutcome } from './queryOutcome'
import { QueryText } from './QueryText'
import { RequestRow } from './RequestRow'
import styles from './RequestsPage.module.css'

/** Who asked, who approved and what ran. Never what a query returned. */
export function HistoryPage({ owner }: { owner: boolean }) {
  const [params] = useSearchParams()
  const view = params.get('view') === 'requests' ? 'requests' : 'queries'
  const tab = (to: typeof view, label: string) => (
    <Link
      to={to === 'queries' ? '/history' : `/history?view=${to}`}
      className={styles.tab}
      aria-current={view === to ? 'page' : undefined}
    >
      {label}
    </Link>
  )
  return (
    <Page title="History">
      <InfoBox>
        Who asked for access, who approved it, and every query that leasegate
        ran. What a query returned is not here: only the person who asked sees
        it. leasegate does not see what people do with a temporary database
        user.
        {owner && (
          <>
            {' '}
            <Link to="/settings">Choose who else can see this page.</Link>
          </>
        )}
      </InfoBox>
      <nav className={styles.tabs} aria-label="History lists">
        {tab('queries', 'Queries')}
        {tab('requests', 'Access requests')}
      </nav>
      {view === 'queries' ? <QueryHistory /> : <RequestHistory />}
    </Page>
  )
}

function QueryHistory() {
  const queries = useHistoryQueries()
  return (
    <OlderPages
      query={queries}
      empty="No query has run through leasegate yet."
      more="Show older queries"
    >
      {(list) => (
        <Table
          columns={['Query', 'Requested by', 'Approved by', 'Outcome', '']}
        >
          {list.map((q) => (
            <QueryRow key={q.id} query={q} />
          ))}
        </Table>
      )}
    </OlderPages>
  )
}

function QueryRow({ query: q }: { query: HistoryQuery }) {
  return (
    <tr>
      <td className={styles.what}>
        <strong>
          {q.operation} on {q.database}.{q.collection}
        </strong>
        <Muted>
          {q.cluster_name} · <TimeAgo iso={q.time} /> · {q.reason}
        </Muted>
        <details>
          <summary>Show query</summary>
          <QueryText text={q.text} />
        </details>
      </td>
      <td>
        <PersonLabel person={q.requester} />
      </td>
      <td>
        <Approvers approvals={q.approvals} />
      </td>
      <td>{queryOutcome(q)}</td>
      <td className={styles.open}>
        <Link
          to={`/requests/${q.request_id}`}
          aria-label={`Open request for ${q.cluster_name} by ${personName(q.requester)}`}
        >
          Open
        </Link>
      </td>
    </tr>
  )
}

function RequestHistory() {
  const requests = useHistoryRequests()
  return (
    <OlderPages
      query={requests}
      empty="Nobody has asked for access yet."
      more="Show older requests"
    >
      {(list) => (
        <Table
          columns={[
            'Request',
            'Requested by',
            'Approved by',
            'Status',
            'Asked',
            '',
          ]}
        >
          {list.map((r) => (
            <RequestRow key={r.id} request={r} approvers />
          ))}
        </Table>
      )}
    </OlderPages>
  )
}
