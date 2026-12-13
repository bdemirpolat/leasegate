import { useAudit } from '../../api/audit'
import { InfoBox } from '../../components/InfoBox'
import { Muted } from '../../components/Muted'
import { OlderPages } from '../../components/OlderPages'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { formatTime } from '../../lib/time'

/** Everything that happened, newest first. */
export function AuditPage() {
  const audit = useAudit()
  return (
    <Page title="Audit log">
      <InfoBox>
        Every login, change, approval and temporary user is written here. Nobody
        can change or delete an entry in leasegate.
      </InfoBox>
      <OlderPages query={audit} empty="Nothing yet." more="Show older events">
        {(events) => (
          <Table columns={['Time', 'Who', 'Action', 'Details']}>
            {events.map((e) => (
              <tr key={e.id}>
                <td>
                  <time dateTime={e.time}>{formatTime(e.time)}</time>
                </td>
                <td>{e.actor_name || e.actor}</td>
                <td>{e.action.replaceAll('_', ' ')}</td>
                <td>
                  {e.details}
                  <Muted>
                    {[...new Set([e.cluster_id, e.target])]
                      .filter(Boolean)
                      .join(' · ')}
                  </Muted>
                </td>
              </tr>
            ))}
          </Table>
        )}
      </OlderPages>
    </Page>
  )
}
