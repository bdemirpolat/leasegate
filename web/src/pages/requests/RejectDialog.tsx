import { useState } from 'react'
import { useRejectRequest, type AccessRequest } from '../../api/requests'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Field } from '../../components/Field'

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
        {r.requester.email} gets no access to {r.resources.join(', ')} on{' '}
        {r.cluster_name}.
      </p>
      <Field label="Reason" hint="The requester sees this.">
        {(control) => (
          <textarea
            {...control}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            rows={3}
            maxLength={500}
            required
          />
        )}
      </Field>
    </ConfirmDialog>
  )
}
