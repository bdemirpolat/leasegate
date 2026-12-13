import { useState } from 'react'
import { accessLabels } from '../../api/policies'
import {
  personName,
  useApproveRequest,
  type AccessRequest,
} from '../../api/requests'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CodeField } from '../../components/CodeField'
import { Dialog } from '../../components/Dialog'
import { Form, FormButtons } from '../../components/Form'
import { QueryText } from './QueryText'

type Props = { request: AccessRequest; onClose: () => void }

/** Repeats what is approved, and asks for the code if the step needs one. */
export function ApproveDialog({ request: r, onClose }: Props) {
  const approve = useApproveRequest(r.id)
  const [code, setCode] = useState('')
  const needsCode = r.steps[r.approvals.length]?.require_code ?? false
  return (
    <Dialog title="Approve this request?" onClose={onClose}>
      <Form
        onSubmit={() =>
          approve.mutate(code, {
            onSuccess: onClose,
            onError: () => setCode(''),
          })
        }
      >
        {r.query ? (
          <>
            <p>
              <strong>{personName(r.requester)}</strong> may run this{' '}
              <strong>{r.query.operation}</strong> on{' '}
              <strong>{r.resources.join(', ')}</strong> on{' '}
              <strong>{r.cluster_name}</strong>, once. Only they see the result.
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
        {approve.error && <Alert>{approve.error.message}</Alert>}
        <FormButtons>
          <Button type="submit" disabled={approve.isPending}>
            Approve
          </Button>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
        </FormButtons>
      </Form>
    </Dialog>
  )
}
