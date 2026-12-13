import { Link } from 'react-router'
import { useActivity, type Activity } from '../../api/history'
import { Badge } from '../../components/Badge'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page, Panel } from '../../components/Page'
import { PersonLabel } from '../../components/PersonLabel'
import { Table } from '../../components/Table'
import { TimeAgo } from '../../components/Time'
import { formatHour } from '../../lib/time'
import { AccessFlow } from './AccessFlow'
import styles from './ActivityPage.module.css'
import { HourBars } from './HourBars'

/** The last 24 hours, for the people who see the history. */
export function ActivityPage() {
  const activity = useActivity()
  return (
    <Page title="Activity">
      <InfoBox>
        The last 24 hours: who had access to which database, and who approved
        it. leasegate does not see what a person did with a temporary user, so
        this shows what they could reach. Queries are the ones leasegate ran.
      </InfoBox>
      <Loaded query={activity}>{(data) => <Report activity={data} />}</Loaded>
    </Page>
  )
}

function Report({ activity: a }: { activity: Activity }) {
  const who = (agent: boolean) =>
    new Set(
      a.access
        .filter((x) => !!x.who.agent === agent)
        .map((x) => `${x.who.id}/${x.who.agent ?? ''}`),
    ).size
  const tiles = [
    ['People with access', who(false)],
    ['Agents with access', who(true)],
    [
      'Collections reached',
      new Set(a.access.map((x) => `${x.cluster_name}/${x.resource}`)).size,
    ],
    ['Queries run', a.hours.reduce((sum, h) => sum + h.queries, 0)],
    ['Approvals', a.approved],
    ['Rejections', a.rejected],
  ] as const
  return (
    <>
      <dl className={styles.tiles}>
        {tiles.map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <Panel>
        <h2>Who reached what</h2>
        {a.access.length === 0 ? (
          <Muted>Nobody had access in the last 24 hours.</Muted>
        ) : (
          <AccessFlow access={a.access} />
        )}
        {a.truncated && (
          <Muted>There is more: only the busiest 200 are shown.</Muted>
        )}
      </Panel>
      <Panel>
        <h2>Per hour</h2>
        <div className={styles.charts}>
          <HourBars title="Access requests" hours={a.hours} value="requests" />
          <HourBars title="Queries run" hours={a.hours} value="queries" />
        </div>
        <details>
          <summary>Show as table</summary>
          <Table columns={['From', 'Access requests', 'Queries run']}>
            {a.hours.map((h) => (
              <tr key={h.start}>
                <td>{formatHour(h.start)}</td>
                <td>{h.requests}</td>
                <td>{h.queries}</td>
              </tr>
            ))}
          </Table>
        </details>
      </Panel>
      <Panel>
        <h2>Who approved what</h2>
        <Decisions decisions={a.decisions} />
      </Panel>
      {a.access.length > 0 && (
        <>
          <h2>All access</h2>
          <Table
            columns={[
              'Who',
              'Database',
              'Collection',
              'Access',
              'Requests',
              'Queries',
            ]}
          >
            {a.access.map((x) => (
              <tr
                key={`${x.who.id}/${x.who.agent ?? ''}/${x.cluster_name}/${x.resource}`}
              >
                <td>
                  <PersonLabel person={x.who} />
                </td>
                <td>{x.cluster_name}</td>
                <td>{x.resource}</td>
                <td>{x.write ? 'Write' : 'Read'}</td>
                <td>{x.requests}</td>
                <td>{x.queries}</td>
              </tr>
            ))}
          </Table>
        </>
      )}
    </>
  )
}

function Decisions({ decisions }: { decisions: Activity['decisions'] }) {
  if (decisions.length === 0)
    return <Muted>No decision in the last 24 hours.</Muted>
  return (
    <ul className={styles.decisions}>
      {decisions.map((d) => (
        <li key={d.id}>
          <Badge muted>{d.rejected ? '✕ Rejected' : '✓ Approved'}</Badge>
          <span>
            <strong>{d.by}</strong> {d.rejected ? 'rejected' : 'approved'}{' '}
            {d.access} access of <PersonLabel person={d.requester} /> to{' '}
            {d.cluster_name}: {d.resources.join(', ')}
          </span>
          <Link to={`/requests/${d.request_id}`}>
            <TimeAgo iso={d.time} />
          </Link>
        </li>
      ))}
    </ul>
  )
}
