import { useState } from 'react'
import { useParams } from 'react-router'
import { accessLabels } from '../../api/policies'
import {
  personName,
  useCancelRequest,
  useNewPassword,
  useRequest,
  useRevokeAccess,
  useTakeAccess,
  type AccessRequest,
} from '../../api/requests'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { FormButtons } from '../../components/Form'
import { Loaded } from '../../components/Loaded'
import { Page, Panel } from '../../components/Page'
import { Countdown, TimeAgo } from '../../components/Time'
import { plural } from '../../lib/plural'
import { ApproveDialog } from './ApproveDialog'
import { CredentialsDialog } from './CredentialsDialog'
import { Queries } from './Queries'
import { QueryText } from './QueryText'
import { RejectDialog } from './RejectDialog'
import { Result } from './Result'
import styles from './RequestPage.module.css'
import { StatusBadge } from './StatusBadge'
import { Steps } from './Steps'

export function RequestPage() {
  const { id = '' } = useParams()
  const request = useRequest(id)
  return (
    <Page
      title={request.data ? `Access to ${request.data.cluster_name}` : 'Access'}
      actions={request.data && <StatusBadge status={request.data.status} />}
    >
      <Loaded query={request}>
        {(r) => <Content key={r.id} request={r} />}
      </Loaded>
    </Page>
  )
}

function Content({ request: r }: { request: AccessRequest }) {
  const [open, setOpen] = useState<
    'approve' | 'reject' | 'cancel' | 'password' | 'revoke'
  >()
  const close = () => setOpen(undefined)
  const take = useTakeAccess(r.id)
  const rotate = useNewPassword(r.id)
  const cancel = useCancelRequest(r.id)
  const revoke = useRevokeAccess(r.id)
  const credentials = take.data ?? rotate.data
  const what = `${r.resources.join(', ')} on ${r.cluster_name}`

  return (
    <>
      <Panel>
        <dl className={styles.details}>
          <dt>Requested by</dt>
          <dd>
            {personName(r.requester)} ({r.requester.idp_id}),{' '}
            <TimeAgo iso={r.created_at} />
          </dd>
          <dt>Collections</dt>
          <dd>{r.resources.join(', ')}</dd>
          <dt>Access</dt>
          <dd>
            {accessLabels[r.access]}
            {r.query ? `, one ${r.query.operation}` : `, for ${r.minutes} min`}
          </dd>
          <dt>Policy</dt>
          <dd>{r.policy_name}</dd>
          <dt>Reason</dt>
          <dd>{r.reason}</dd>
          {r.status === 'active' && r.expires_at && (
            <>
              <dt>Time left</dt>
              <dd>
                <Countdown iso={r.expires_at} />
              </dd>
            </>
          )}
          {r.reading && (
            <>
              <dt>Read</dt>
              <dd>
                {r.reading.documents} of{' '}
                {plural(r.reading.max_documents, 'document')},{' '}
                {size(r.reading.bytes)} of {size(r.reading.max_bytes)}
              </dd>
              <dt>Agent, last 24 hours</dt>
              <dd>
                {plural(r.reading.agent_documents_24h, 'document')} read, all
                requests
              </dd>
            </>
          )}
          {r.end_note && (
            <>
              <dt>Note</dt>
              <dd>{r.end_note}</dd>
            </>
          )}
        </dl>
        {r.can_take && (
          <p>
            Approved. Take the access within 24 hours. Your {r.minutes} minutes
            start then, and the password is shown once.
          </p>
        )}
        {r.query && <QueryText text={r.query.text} />}
        {r.query && r.status === 'approved' && (
          <p>Approved. leasegate runs the query now.</p>
        )}
        {take.error && <Alert>{take.error.message}</Alert>}
        {(r.can_approve ||
          r.can_take ||
          r.can_new_password ||
          r.can_cancel ||
          r.can_revoke) && (
          <FormButtons>
            {r.can_approve && (
              <>
                <Button onClick={() => setOpen('approve')}>Approve</Button>
                <Button variant="danger" onClick={() => setOpen('reject')}>
                  Reject
                </Button>
              </>
            )}
            {r.can_take && (
              <Button onClick={() => take.mutate()} disabled={take.isPending}>
                {take.isPending ? 'Creating the user…' : 'Take access'}
              </Button>
            )}
            {r.can_new_password && (
              <Button variant="secondary" onClick={() => setOpen('password')}>
                New password
              </Button>
            )}
            {r.can_cancel && (
              <Button variant="secondary" onClick={() => setOpen('cancel')}>
                Cancel request
              </Button>
            )}
            {r.can_revoke && (
              <Button variant="danger" onClick={() => setOpen('revoke')}>
                End access now
              </Button>
            )}
          </FormButtons>
        )}
      </Panel>
      {(r.result_until || r.result_deleted) && <Result request={r} />}
      {r.mode === 'query' && (!r.query || r.status === 'done') && (
        <Queries request={r} />
      )}
      <Panel>
        <h2>Approval</h2>
        <Steps request={r} />
      </Panel>

      {open === 'approve' && <ApproveDialog request={r} onClose={close} />}
      {open === 'reject' && <RejectDialog request={r} onClose={close} />}
      {open === 'cancel' && (
        <ConfirmDialog
          title="Cancel this request?"
          confirmLabel="Cancel request"
          cancelLabel="Keep it"
          change={cancel}
          input={undefined}
          onClose={close}
        >
          <p>Your request for {what} is closed. You can make a new one.</p>
        </ConfirmDialog>
      )}
      {open === 'password' && (
        <ConfirmDialog
          title="Make a new password?"
          confirmLabel="New password"
          change={rotate}
          input={undefined}
          onClose={close}
        >
          <p>
            The current temporary user for {what} is removed now and open
            connections stop. A new temporary user is created with the same end
            time.
          </p>
        </ConfirmDialog>
      )}
      {open === 'revoke' && (
        <ConfirmDialog
          title="End this access?"
          confirmLabel="End access"
          change={revoke}
          input={undefined}
          onClose={close}
        >
          <p>
            The temporary user of {personName(r.requester)} for {what} is
            removed now. Open connections and running queries stop.
          </p>
        </ConfirmDialog>
      )}
      {credentials && (
        <CredentialsDialog
          credentials={credentials}
          onClose={() => {
            take.reset()
            rotate.reset()
          }}
        />
      )}
    </>
  )
}

/** "12 KB" or "1.5 MB": a small read must not show as "0 MB". */
function size(bytes: number): string {
  const [unit, one] = bytes < 1 << 20 ? ['KB', 1 << 10] : ['MB', 1 << 20]
  return `${Number((bytes / Number(one)).toFixed(1))} ${unit}`
}
