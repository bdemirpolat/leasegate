import { useState } from 'react'
import { useAgents, useCreateAgent, useDeleteAgent } from '../../api/agents'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Badge } from '../../components/Badge'
import { Checkbox } from '../../components/Choices'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { CopyField } from '../../components/CopyField'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Table } from '../../components/Table'
import { formatTime } from '../../lib/time'

/** The keys with which the user's agents ask for access over MCP. */
export function AgentKeys() {
  const agents = useAgents()
  const create = useCreateAgent()
  const remove = useDeleteAgent()
  const [name, setName] = useState('')
  const [approves, setApproves] = useState(false)
  const [removing, setRemoving] = useState<{ id: string; name: string }>()
  const url = `${window.location.origin}/mcp`

  return (
    <>
      <h2>Agents</h2>
      <Muted>
        An agent, for example a coding assistant, can ask for access in your
        name. It gets only what the policies for agents give. It can approve
        only if you allow it here and the policy step allows agents too.
      </Muted>
      <InfoBox>
        <p>
          Remove permanent database passwords from the computer of your agent,
          for example in .env files. With one, it can skip leasegate.
        </p>
        <p>What your agent reads, it may send to its AI provider.</p>
        <p>Read each write before you or a colleague approves it.</p>
      </InfoBox>
      <Loaded query={agents} empty="You have no agent keys.">
        {(list) => (
          <Table columns={['Name', 'Works until', '']}>
            {list.map((a) => {
              const ended = new Date(a.expires_at) <= new Date()
              return (
                <tr key={a.id}>
                  <td>
                    {a.name} {a.approves && <Badge muted>May approve</Badge>}
                  </td>
                  <td>{ended ? 'Ended' : formatTime(a.expires_at)}</td>
                  <td>
                    <Button
                      variant="danger"
                      aria-label={`Remove ${a.name}`}
                      onClick={() => setRemoving(a)}
                    >
                      Remove
                    </Button>
                  </td>
                </tr>
              )
            })}
          </Table>
        )}
      </Loaded>
      {create.data && (
        <>
          <CopyField
            label="Key"
            value={create.data.token}
            hint="Shown only once. It works for 30 days. Keep it out of git and chats."
          />
          <CopyField label="MCP server address" value={url} />
          <CopyField
            label="Header"
            value={`Authorization: Bearer ${create.data.token}`}
            hint="Add an MCP server (streamable HTTP) with this address and header to your agent."
          />
        </>
      )}
      <Form
        onSubmit={() =>
          create.mutate(
            { name: name.trim(), approves },
            {
              onSuccess: () => {
                setName('')
                setApproves(false)
              },
            },
          )
        }
      >
        <Field label="New agent name">
          {(control) => (
            <input
              {...control}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="laptop-assistant"
              required
              maxLength={40}
              autoComplete="off"
            />
          )}
        </Field>
        <Checkbox
          label="This agent may approve requests for me"
          checked={approves}
          onChange={setApproves}
        />
        {approves && (
          <Muted>
            Only read access, and only where a policy step allows agents. An
            agent can be tricked by text it reads, so give this to an agent that
            does nothing else.
          </Muted>
        )}
        {create.error && <Alert>{create.error.message}</Alert>}
        <FormButtons>
          <Button type="submit" disabled={create.isPending}>
            Make key
          </Button>
        </FormButtons>
      </Form>
      {removing && (
        <ConfirmDialog
          title={`Remove ${removing.name}?`}
          confirmLabel="Remove"
          change={remove}
          input={removing.id}
          onClose={() => {
            setRemoving(undefined)
            create.reset()
          }}
        >
          <p>
            The key stops working and all access of this agent ends now,
            including running queries.
          </p>
        </ConfirmDialog>
      )}
    </>
  )
}
