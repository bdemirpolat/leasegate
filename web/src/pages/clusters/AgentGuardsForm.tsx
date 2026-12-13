import { useState } from 'react'
import { useSaveAgentGuards, type Cluster } from '../../api/clusters'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Checkbox } from '../../components/Choices'
import { Dialog } from '../../components/Dialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'

type Props = { cluster: Cluster; onClose: () => void }

/** What agents may approve on a database. */
export function AgentGuardsForm({ cluster, onClose }: Props) {
  const save = useSaveAgentGuards(cluster.id)
  const [text, setText] = useState(cluster.sensitive.join('\n'))
  const [person, setPerson] = useState(cluster.require_person)
  return (
    <Dialog
      title={`Agent approvals on ${cluster.name}`}
      onClose={onClose}
      easyClose={false}
    >
      <Form
        onSubmit={() =>
          save.mutate(
            {
              sensitive: text
                .split('\n')
                .map((line) => line.trim())
                .filter(Boolean),
              require_person: person,
            },
            { onSuccess: () => onClose() },
          )
        }
      >
        <InfoBox>
          <p>
            Agents only approve read access, and only where a policy step allows
            them. Here you can limit that more. It holds for approvals from now
            on.
          </p>
        </InfoBox>
        <Field
          label="Sensitive collections"
          hint="Agents never approve access to these. One per line, as database.collection or database.*"
        >
          {(control) => (
            <textarea
              {...control}
              rows={5}
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder="shop.payments"
              spellCheck={false}
              autoComplete="off"
            />
          )}
        </Field>
        <Checkbox
          label="A person must approve: agents alone cannot complete a request"
          checked={person}
          onChange={setPerson}
        />
        {save.error && <Alert>{save.error.message}</Alert>}
        <FormButtons>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={save.isPending}>
            Save
          </Button>
        </FormButtons>
      </Form>
    </Dialog>
  )
}
