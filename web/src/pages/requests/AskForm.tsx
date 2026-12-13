import { useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { anyGroup, useGroupLabel } from '../../api/groups'
import type { Policy } from '../../api/policies'
import { useCreateRequest, type CreateRequestInput } from '../../api/requests'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { ReasonField } from './ReasonField'

type Props = {
  policy: Policy
  /** What goes to the approvers, for example "request". */
  what: string
  /** What happens after the last approval. */
  then: string
  disabled?: boolean
  /** The fields of this way of asking, or undefined when they are not valid. */
  fields: () => Omit<CreateRequestInput, 'policy_id' | 'reason'> | undefined
  children: ReactNode
}

/** What both ways of asking share: who approves, the reason and sending. */
export function AskForm({
  policy,
  what,
  then,
  disabled = false,
  fields,
  children,
}: Props) {
  const create = useCreateRequest()
  const groupLabel = useGroupLabel()
  const navigate = useNavigate()
  const [reason, setReason] = useState('')

  const submit = () => {
    const own = fields()
    if (!own) return
    create.mutate(
      { ...own, policy_id: policy.id, reason: reason.trim() },
      { onSuccess: (r) => void navigate(`/requests/${r.id}`) },
    )
  }

  return (
    <Form onSubmit={submit}>
      <InfoBox>
        Your {what} goes to{' '}
        <strong>
          {policy.steps
            .map((s) => anyGroup(s.approvers, groupLabel))
            .join(', then to ')}
        </strong>
        . After the {policy.steps.length > 1 && 'last '}approval {then}
      </InfoBox>
      {children}
      <ReasonField
        value={reason}
        onChange={setReason}
        hint="The approvers see this."
      />
      {create.error && <Alert>{create.error.message}</Alert>}
      <FormButtons>
        <Button type="submit" disabled={create.isPending || disabled}>
          Send request
        </Button>
        <Button variant="secondary" to="/">
          Cancel
        </Button>
      </FormButtons>
    </Form>
  )
}
