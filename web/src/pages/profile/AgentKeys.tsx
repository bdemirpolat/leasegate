import { useState } from 'react'
import { useAgents, useCreateAgent, useDeleteAgent } from '../../api/agents'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { CopyField } from '../../components/CopyField'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Table } from '../../components/Table'

/** The keys with which the user's agents ask for access over MCP. */
export function AgentKeys() {
  const agents = useAgents()
  const create = useCreateAgent()
  const remove = useDeleteAgent()
  const [name, setName] = useState('')
  const [removing, setRemoving] = useState<{ id: string; name: string }>()
  const url = `${window.location.origin}/mcp`

  return (
    <>
      <h2>Agents</h2>
      <Muted>
        An agent, for example a coding assistant, can ask for access in your
        name. It gets only what the policies for agents give, people approve it,
        and it can never approve anything.
      </Muted>
      <Loaded query={agents} empty="You have no agent keys.">
        {(list) => (
          <Table columns={['Name', 'Works until', '']}>
            {list.map((a) => {
              const ended = new Date(a.expires_at) <= new Date()
              return (
                <tr key={a.id}>
                  <td>{a.name}</td>
                  <td>
                    {ended
                      ? 'Ended'
                      : new Date(a.expires_at).toLocaleDateString()}
                  </td>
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
          create.mutate(name.trim(), { onSuccess: () => setName('') })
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
