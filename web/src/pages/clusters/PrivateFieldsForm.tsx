import { useState } from 'react'
import {
  useSavePrivateFields,
  type Cluster,
  type PrivateFields,
} from '../../api/clusters'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'

type Props = { cluster: Cluster; onClose: () => void }

/** The fields of a database that agents never read. */
export function PrivateFieldsForm({ cluster, onClose }: Props) {
  const save = useSavePrivateFields(cluster.id)
  const [text, setText] = useState(() =>
    cluster.private_fields
      .map((p) => `${p.collection}: ${p.fields.join(', ')}`)
      .join('\n'),
  )
  return (
    <Dialog
      title={`Private fields of ${cluster.name}`}
      onClose={onClose}
      easyClose={false}
    >
      <Form
        onSubmit={() =>
          save.mutate(parse(text), { onSuccess: () => onClose() })
        }
      >
        <InfoBox>
          <p>
            Agents never get these fields: not in a result, a filter or a sort.
            People see what their policy gives.
          </p>
          <p>
            On a collection with private fields, agents cannot write. On this
            whole database they get no temporary user and cannot read views.
          </p>
          <p>
            Check copies too: the same data in another field or collection is
            not hidden.
          </p>
        </InfoBox>
        <Field
          label="Private fields"
          hint="One collection per line, as database.collection: field, field. A field inside another one is like profile.phone."
        >
          {(control) => (
            <textarea
              {...control}
              rows={6}
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder="shop.users: email, profile.phone"
              spellCheck={false}
              autoComplete="off"
            />
          )}
        </Field>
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

/** One "database.collection: field, field" per line. The server checks them. */
function parse(text: string): PrivateFields[] {
  return text
    .split('\n')
    .filter((line) => line.trim() !== '')
    .map((line) => {
      const [collection, ...fields] = line.split(':')
      return {
        collection: collection.trim(),
        fields: fields
          .join(':')
          .split(',')
          .map((f) => f.trim())
          .filter(Boolean),
      }
    })
}
