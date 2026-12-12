import { useState } from 'react'
import { useSaveLocalGroup, type Group } from '../../api/groups'
import { useUsers } from '../../api/users'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Choices } from '../../components/Choices'
import { Dialog } from '../../components/Dialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'

type Props = {
  /** The group to change, or undefined for a new one. */
  group?: Group
  onClose: () => void
}

export function LocalGroupForm({ group, onClose }: Props) {
  const save = useSaveLocalGroup()
  const users = useUsers()
  const [name, setName] = useState(group?.name ?? '')
  const [members, setMembers] = useState(group?.members ?? [])
  const error = save.error ?? users.error
  return (
    <Dialog
      title={group ? `Edit ${group.name}` : 'Add local group'}
      onClose={onClose}
      easyClose={false}
    >
      <Form
        onSubmit={() => save.mutate({ name, members }, { onSuccess: onClose })}
      >
        <InfoBox>
          The people below come from your identity providers (the name in
          brackets). The group itself exists only in leasegate: nothing changes
          in your identity provider.
        </InfoBox>
        {!group && (
          <Field label="Name" hint="Small letters, digits and dashes.">
            {(control) => (
              <input
                {...control}
                value={name}
                onChange={(e) => setName(e.target.value.trim().toLowerCase())}
                placeholder="data-team"
                required
                pattern="[a-z0-9\-]+"
                title="Small letters, digits and dashes only"
                maxLength={40}
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </Field>
        )}
        <Choices
          label="Members"
          options={(users.data ?? []).map((u) => ({
            value: u.id,
            label: `${u.email} (${u.idp_id})`,
          }))}
          value={members}
          onChange={setMembers}
          hint="People appear here after their first login, or after the next group sync of their identity provider (Entra ID and Google Workspace)."
        />
        {error && <Alert>{error.message}</Alert>}
        <FormButtons>
          <Button type="submit" disabled={save.isPending}>
            Save
          </Button>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
        </FormButtons>
      </Form>
    </Dialog>
  )
}
