import { useState } from 'react'
import { useNavigate } from 'react-router'
import { useGroupLabel } from '../../api/groups'
import {
  accessLabels,
  useAccess,
  type Access,
  type Policy,
} from '../../api/policies'
import { useCreateRequest } from '../../api/requests'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Choices } from '../../components/Choices'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Page, Panel } from '../../components/Page'
import { QueryForm } from './QueryForm'

/** Asks for access with one of the policies the user may use. */
export function NewRequestPage() {
  const access = useAccess()
  const [chosen, setChosen] = useState<string>()
  return (
    <Page title="Ask for access" narrow>
      <Loaded
        query={access}
        empty="No policy gives you access to a database yet. Ask your leasegate admin."
      >
        {(policies) => {
          const policy = policies.find((p) => p.id === chosen) ?? policies[0]
          return (
            <Panel>
              <Field label="Policy">
                {(control) => (
                  <select
                    {...control}
                    value={policy?.id}
                    onChange={(e) => setChosen(e.target.value)}
                  >
                    {policies.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.cluster_name} - {p.name}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
              {policy?.queries ? (
                <QueryForm key={policy.id} policy={policy} />
              ) : (
                policy && <RequestForm key={policy.id} policy={policy} />
              )}
            </Panel>
          )
        }}
      </Loaded>
    </Page>
  )
}

function RequestForm({ policy }: { policy: Policy }) {
  const create = useCreateRequest()
  const groupLabel = useGroupLabel()
  const navigate = useNavigate()
  const only = policy.resources.length === 1
  const [resources, setResources] = useState(only ? policy.resources : [])
  const [access, setAccess] = useState<Access>('read')
  const [minutes, setMinutes] = useState(
    String(Math.min(60, policy.max_minutes)),
  )
  const [reason, setReason] = useState('')
  const [idempotencyKey] = useState(() => crypto.randomUUID())

  return (
    <Form
      onSubmit={() =>
        create.mutate(
          {
            input: {
              policy_id: policy.id,
              resources,
              access,
              minutes: Number(minutes),
              reason: reason.trim(),
            },
            idempotencyKey,
          },
          { onSuccess: (r) => void navigate(`/requests/${r.id}`) },
        )
      }
    >
      <InfoBox>
        Your request goes to{' '}
        <strong>
          {policy.steps
            .map((s) => s.approvers.map(groupLabel).join(' or '))
            .join(', then to ')}
        </strong>
        . After the {policy.steps.length > 1 && 'last '}approval you take the
        access and get a temporary MongoDB user.
      </InfoBox>
      <Choices
        label="Collections"
        options={policy.resources.map((r) => ({ value: r, label: r }))}
        value={resources}
        onChange={setResources}
        hint="Choose only what you need."
      />
      {policy.access === 'write' && (
        <Field label="Access">
          {(control) => (
            <select
              {...control}
              value={access}
              onChange={(e) =>
                setAccess(e.target.value === 'write' ? 'write' : 'read')
              }
            >
              <option value="read">{accessLabels.read}</option>
              <option value="write">{accessLabels.write}</option>
            </select>
          )}
        </Field>
      )}
      <Field
        label="Minutes"
        hint={`At most ${policy.max_minutes}. The time starts when you take the access.`}
      >
        {(control) => (
          <input
            {...control}
            type="number"
            value={minutes}
            onChange={(e) => setMinutes(e.target.value)}
            min={1}
            max={policy.max_minutes}
            required
          />
        )}
      </Field>
      <Field label="Reason" hint="The approvers see this.">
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
      {create.error && <Alert>{create.error.message}</Alert>}
      <FormButtons>
        <Button
          type="submit"
          disabled={create.isPending || resources.length === 0}
        >
          Send request
        </Button>
        <Button variant="secondary" to="/">
          Cancel
        </Button>
      </FormButtons>
    </Form>
  )
}
