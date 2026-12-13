import type { AccessRequest } from '../../api/requests'
import { Muted } from '../../components/Muted'
import { PersonLabel } from '../../components/PersonLabel'

/** Who approved, in step order. */
export function Approvers({
  approvals,
}: {
  approvals: AccessRequest['approvals']
}) {
  if (approvals.length === 0) return <Muted>Nobody</Muted>
  return approvals.map((a) => (
    <div key={a.by.id}>
      <PersonLabel person={a.by} />
    </div>
  ))
}
