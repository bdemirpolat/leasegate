import { useAudit } from '../../api/audit'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { formatTime } from '../../lib/time'

/** Everything that happened, newest first. */
export function AuditPage() {
  const audit = useAudit()
  const events = audit.data?.pages.flat() ?? []
  return (
    <Page title="Audit log">
      <InfoBox>
        Every login, change, approval and temporary user is written here. Nobody
        can change or delete an entry in leasegate.
      </InfoBox>
      {audit.isPending && <Muted>Loading…</Muted>}
      {audit.data && events.length === 0 && <Muted>Nothing yet.</Muted>}
      {events.length > 0 && (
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
      {audit.error && <Alert>{audit.error.message}</Alert>}
      {(audit.hasNextPage || audit.isError) && (
        <FormButtons>
          <Button
            variant="secondary"
            disabled={audit.isFetching}
            onClick={() =>
              void (audit.data ? audit.fetchNextPage() : audit.refetch())
            }
          >
            {audit.isError ? 'Try again' : 'Show older events'}
          </Button>
        </FormButtons>
      )}
    </Page>
  )
}
