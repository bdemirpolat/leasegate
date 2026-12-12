import { useGroupLabel } from '../../api/groups'
import type { AccessRequest } from '../../api/requests'
import { Badge } from '../../components/Badge'
import { Muted } from '../../components/Muted'
import { TimeAgo } from '../../components/Time'
import styles from './Steps.module.css'

/** The approval steps: who approved, and who is next. */
export function Steps({ request: r }: { request: AccessRequest }) {
  const groupLabel = useGroupLabel()
  return (
    <ol className={styles.steps}>
      {r.steps.map((step, i) => {
        const approval = r.approvals[i]
        const current = r.status === 'pending' && i === r.approvals.length
        return (
          // oxlint-disable-next-line react/no-array-index-key -- steps have no ID and never move
          <li key={i}>
            <strong>{step.approvers.map(groupLabel).join(' or ')}</strong>
            {step.require_code && <Badge muted>6-digit code</Badge>}
            <Muted>
              {approval ? (
                <>
                  Approved by {approval.by.email} ({approval.by.idp_id}),{' '}
                  <TimeAgo iso={approval.time} />
                  {approval.code_checked && ', code checked'}
                </>
              ) : current ? (
                'Waiting for approval'
              ) : r.status === 'pending' ? (
                'Next'
              ) : (
                'Not approved'
              )}
            </Muted>
          </li>
        )
      })}
    </ol>
  )
}
