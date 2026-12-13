import { useState } from 'react'
import { useClusters, type Cluster } from '../../api/clusters'
import { useGroupLabel } from '../../api/groups'
import { Badge } from '../../components/Badge'
import { Button } from '../../components/Button'
import { FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { AgentGuardsForm } from './AgentGuardsForm'
import { ClusterForm } from './ClusterForm'
import { PrivateFieldsForm } from './PrivateFieldsForm'
import styles from './ClustersPage.module.css'

/**
 * Admins connect databases and choose who may use and manage them. Managers
 * set the private fields and agent approvals of theirs.
 */
export function ClustersPage({ admin }: { admin: boolean }) {
  const clusters = useClusters()
  const [open, setOpen] = useState<Cluster | 'new'>()
  const [hiding, setHiding] = useState<Cluster>()
  const [guarding, setGuarding] = useState<Cluster>()
  const groupLabel = useGroupLabel()
  return (
    <Page
      title="Databases"
      actions={
        admin && <Button onClick={() => setOpen('new')}>Add database</Button>
      }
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
                <td className={styles.name}>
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
                  {c.private_fields.length > 0 && (
                    <Muted>
                      Hidden from agents:{' '}
                      {c.private_fields
                        .map((p) => `${p.collection} (${p.fields.join(', ')})`)
                        .join(', ')}
                    </Muted>
                  )}
                  {c.sensitive.length > 0 && (
                    <Muted>
                      Agents never approve: {c.sensitive.join(', ')}
                    </Muted>
                  )}
                  {c.require_person && <Muted>A person must approve</Muted>}
                </td>
                <td>{c.allowed_idps.join(', ')}</td>
                <td>
                  {c.managers.map(groupLabel).join(', ') || (
                    <Muted>Only admins</Muted>
                  )}
                </td>
                <td className={styles.buttons}>
                  <FormButtons>
                    {admin && (
                      <Button
                        variant="secondary"
                        aria-label={`Edit ${c.name}`}
                        onClick={() => setOpen(c)}
                      >
                        Edit
                      </Button>
                    )}
                    <Button
                      variant="secondary"
                      aria-label={`Private fields of ${c.name}`}
                      onClick={() => setHiding(c)}
                    >
                      Private fields
                    </Button>
                    <Button
                      variant="secondary"
                      aria-label={`Agent approvals on ${c.name}`}
                      onClick={() => setGuarding(c)}
                    >
                      Agent approvals
                    </Button>
                  </FormButtons>
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Loaded>
      {hiding && (
        <PrivateFieldsForm
          cluster={hiding}
          onClose={() => setHiding(undefined)}
        />
      )}
      {guarding && (
        <AgentGuardsForm
          cluster={guarding}
          onClose={() => setGuarding(undefined)}
        />
      )}
      {open && (
        <ClusterForm
          cluster={open === 'new' ? undefined : open}
          onClose={() => setOpen(undefined)}
        />
      )}
    </Page>
  )
}
