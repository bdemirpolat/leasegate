import { useState } from 'react'
import { useClusters } from '../../api/clusters'
import { anyGroup, useGroupLabel } from '../../api/groups'
import {
  accessLabels,
  policyUse,
  useDeletePolicy,
  policyUseLabels,
  usePolicies,
  type Policy,
} from '../../api/policies'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { PolicyForm } from './PolicyForm'

const columns = ['Policy', 'Who can ask', 'What they get', 'Approval', '']

/** Who can ask for what, and who approves it. */
export function PoliciesPage() {
  const policies = usePolicies()
  const clusters = useClusters()
  const remove = useDeletePolicy()
  const groupLabel = useGroupLabel()
  const stepText = (step: Policy['steps'][number]) =>
    anyGroup(step.approvers, groupLabel) +
    (step.require_code ? ' (code)' : '') +
    (step.allow_agents ? ' (agents too)' : '')
  const [editing, setEditing] = useState<Policy | 'new'>()
  const [deleting, setDeleting] = useState<Policy>()
  return (
    <Page
      title="Policies"
      actions={
        <Button
          onClick={() => setEditing('new')}
          disabled={!clusters.data?.length}
        >
          Add policy
        </Button>
      }
    >
      <InfoBox>
        A policy says who can ask for access, what they can get, and who must
        approve. Without a policy nobody can get access, not even an admin.
      </InfoBox>
      <Loaded
        query={policies}
        empty={
          clusters.data?.length === 0
            ? 'Connect a database first, then write a policy for it.'
            : 'No policy yet, so nobody can ask for access.'
        }
      >
        {(list) => (
          <Table columns={columns}>
            {list.map((p) => (
              <tr key={p.id}>
                <td>
                  <strong>{p.name}</strong>
                  <Muted>{p.cluster_name}</Muted>
                </td>
                <td>
                  {p.requesters.map(groupLabel).join(', ')}
                  {(p.agents || p.queries) && (
                    <Muted>{policyUseLabels[policyUse(p)]}</Muted>
                  )}
                </td>
                <td>
                  {p.resources.join(', ')}
                  <Muted>
                    {accessLabels[p.access]},{' '}
                    {p.queries ? 'one query' : `at most ${p.max_minutes} min`}
                  </Muted>
                </td>
                <td>
                  {p.steps.map(stepText).join(', then ')}
                  {p.without_app && (
                    <Muted>
                      Cannot approve with a code yet, no authenticator app:{' '}
                      {p.without_app.join(', ')}
                    </Muted>
                  )}
                </td>
                <td>
                  <FormButtons>
                    <Button
                      variant="secondary"
                      aria-label={`Edit ${p.name}`}
                      onClick={() => setEditing(p)}
                    >
                      Edit
                    </Button>
                    <Button
                      variant="danger"
                      aria-label={`Delete ${p.name}`}
                      onClick={() => setDeleting(p)}
                    >
                      Delete
                    </Button>
                  </FormButtons>
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Loaded>
      {editing && clusters.data && (
        <PolicyForm
          policy={editing === 'new' ? undefined : editing}
          clusters={clusters.data}
          onClose={() => setEditing(undefined)}
        />
      )}
      {deleting && (
        <ConfirmDialog
          title={`Delete ${deleting.name}?`}
          confirmLabel="Delete"
          change={remove}
          input={deleting.id}
          onClose={() => setDeleting(undefined)}
        >
          <p>
            Nobody can ask with this policy for {deleting.cluster_name} any
            more. Temporary users that came from it are removed now.
          </p>
        </ConfirmDialog>
      )}
    </Page>
  )
}
