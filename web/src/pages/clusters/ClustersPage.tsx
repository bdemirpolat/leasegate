import { useState } from 'react'
import { useClusters, type Cluster } from '../../api/clusters'
import { useGroupLabel } from '../../api/groups'
import { Badge } from '../../components/Badge'
import { Button } from '../../components/Button'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { ClusterForm } from './ClusterForm'

/** Admins connect databases and choose who may use and manage them. */
export function ClustersPage() {
  const clusters = useClusters()
  const [open, setOpen] = useState<Cluster | 'new'>()
  const groupLabel = useGroupLabel()
  return (
    <Page
      title="Databases"
      actions={<Button onClick={() => setOpen('new')}>Add database</Button>}
    >
      <InfoBox>
        With an admin user, leasegate creates and removes temporary users.
        Without one, and always on MongoDB Atlas, it only runs approved queries
        with the users you give. Connecting a database gives nobody access:
        write a policy for that.
      </InfoBox>
      <Loaded query={clusters} empty="No database is connected yet.">
        {(list) => (
          <Table columns={['Name', 'Identity providers', 'Managers', '']}>
            {list.map((c) => (
              <tr key={c.id}>
                <td>
                  <strong>{c.name}</strong>
                  {c.no_tls && <Badge>No TLS</Badge>}
                  {c.queries_only && (
                    <>
                      {' '}
                      <Badge muted>
                        {c.kind === 'atlas' ? 'Atlas' : 'No admin user'},{' '}
                        {c.can_write ? 'queries only' : 'read queries'}
                      </Badge>
                    </>
                  )}
                  <Muted>{c.id}</Muted>
                </td>
                <td>{c.allowed_idps.join(', ')}</td>
                <td>
                  {c.managers.map(groupLabel).join(', ') || (
                    <Muted>Only admins</Muted>
                  )}
                </td>
                <td>
                  <Button
                    variant="secondary"
                    aria-label={`Edit ${c.name}`}
                    onClick={() => setOpen(c)}
                  >
                    Edit
                  </Button>
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Loaded>
      {open && (
        <ClusterForm
          cluster={open === 'new' ? undefined : open}
          onClose={() => setOpen(undefined)}
        />
      )}
    </Page>
  )
}
