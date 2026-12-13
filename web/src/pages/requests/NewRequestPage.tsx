import { useState } from 'react'
import { useAccess, type Access, type Policy } from '../../api/policies'
import { AccessField } from '../../components/AccessField'
import { Choices } from '../../components/Choices'
import { Field } from '../../components/Field'
import { Loaded } from '../../components/Loaded'
import { Page, Panel } from '../../components/Page'
import { AskForm } from './AskForm'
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
  const only = policy.resources.length === 1
  const [resources, setResources] = useState(only ? policy.resources : [])
  const [access, setAccess] = useState<Access>('read')
  const [minutes, setMinutes] = useState(
    String(Math.min(60, policy.max_minutes)),
  )

  return (
    <AskForm
      policy={policy}
      what="request"
      then="you take the access and get a temporary MongoDB user."
      disabled={resources.length === 0}
      fields={() => ({ resources, access, minutes: Number(minutes) })}
    >
      <Choices
        label="Collections"
        options={policy.resources.map((r) => ({ value: r, label: r }))}
        value={resources}
        onChange={setResources}
        hint="Choose only what you need."
      />
      {policy.access === 'write' && (
        <AccessField value={access} onChange={setAccess} />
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
    </AskForm>
  )
}
