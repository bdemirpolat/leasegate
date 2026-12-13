import { useState } from 'react'
import { accessLabels } from '../../api/policies'
import {
  personName,
  useApproveRequest,
  type AccessRequest,
} from '../../api/requests'
import { CodeField } from '../../components/CodeField'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { QueryText } from './QueryText'

type Props = { request: AccessRequest; onClose: () => void }

/** Repeats what is approved, and asks for the code if the step needs one. */
export function ApproveDialog({ request: r, onClose }: Props) {
  const approve = useApproveRequest(r.id)
  const [code, setCode] = useState('')
  const needsCode = r.steps[r.approvals.length]?.require_code ?? false
  return (
    <ConfirmDialog
      title="Approve this request?"
      confirmLabel="Approve"
      variant="primary"
      change={approve}
      input={code}
      onError={() => setCode('')}
      onClose={onClose}
    >
      {r.query ? (
        <>
          <p>
            leasegate runs this <strong>{r.query.operation}</strong> on{' '}
            <strong>{r.resources.join(', ')}</strong> on{' '}
            <strong>{r.cluster_name}</strong> once,{' '}
            {r.approvals.length === r.steps.length - 1
              ? 'right after your approval'
              : 'after the last approval'}
            . Only <strong>{personName(r.requester)}</strong> sees the result.
          </p>
          <QueryText text={r.query.text} />
        </>
      ) : (
        <p>
          <strong>{personName(r.requester)}</strong> gets{' '}
          <strong>{accessLabels[r.access].toLowerCase()}</strong> access to{' '}
          <strong>{r.resources.join(', ')}</strong> on{' '}
          <strong>{r.cluster_name}</strong> for{' '}
          <strong>{r.minutes} minutes</strong>.
        </p>
      )}
      {needsCode && (
        <CodeField
          value={code}
          onChange={setCode}
          hint="From your authenticator app. Connect one on your profile page first."
        />
      )}
    </ConfirmDialog>
  )
}
