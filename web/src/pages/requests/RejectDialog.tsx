import { useState } from 'react'
import {
  personName,
  useRejectRequest,
  type AccessRequest,
} from '../../api/requests'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { ReasonField } from './ReasonField'

type Props = { request: AccessRequest; onClose: () => void }

export function RejectDialog({ request: r, onClose }: Props) {
  const reject = useRejectRequest(r.id)
  const [reason, setReason] = useState('')
  return (
    <ConfirmDialog
      title="Reject this request?"
      confirmLabel="Reject"
      change={reject}
      input={reason.trim()}
      onClose={onClose}
    >
      <p>
        {personName(r.requester)} gets no access to {r.resources.join(', ')} on{' '}
        {r.cluster_name}.
      </p>
      <ReasonField
        value={reason}
        onChange={setReason}
        hint="The requester sees this."
      />
    </ConfirmDialog>
  )
}
