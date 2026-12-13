import { useState } from 'react'
import { useMe } from '../../api/auth'
import { useGroupLabel, useGroups, type Group } from '../../api/groups'
import {
  useHistoryViewers,
  useSaveHistoryViewers,
  useSaveOwner,
  type HistoryViewers,
} from '../../api/history'
import { useUsers, type User } from '../../api/users'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Choices } from '../../components/Choices'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Panel } from '../../components/Page'
import { Status } from '../../components/Status'

/** Who sees the history, besides the owner, who alone decides it. */
export function HistorySection() {
  const owner = useMe().data?.is_owner
  return (
    <Panel>
      <h2>History access</h2>
      <InfoBox>
        The history shows who asked, who approved and which queries ran. The
        owner of leasegate sees it, and the people the owner chooses here. Query
        texts can hold data, for example the documents of an insert. Query
        results are never shown.
      </InfoBox>
      {owner ? (
        <>
          <Viewers />
          <Owner />
        </>
      ) : (
        <Muted>Only the owner can change this.</Muted>
      )}
    </Panel>
  )
}

function Viewers() {
  const viewers = useHistoryViewers()
  const groups = useGroups()
  const users = useUsers()
  return (
    <Loaded query={viewers}>
      {(chosen) => (
        <Loaded query={groups}>
          {(g) => (
            <Loaded query={users}>
              {(u) => <ViewersForm chosen={chosen} groups={g} users={u} />}
            </Loaded>
          )}
        </Loaded>
      )}
    </Loaded>
  )
}

/** Hand the owner role to another admin, for example before leaving. */
function Owner() {
  const users = useUsers()
  const save = useSaveOwner()
  const [id, setID] = useState('')
  const [confirm, setConfirm] = useState(false)
  const admins = (users.data ?? []).filter((u) => u.is_admin && !u.is_owner)
  const chosen = admins.find((u) => u.id === id)
  if (admins.length === 0) return null
  return (
    <>
      <Form onSubmit={() => setConfirm(true)}>
        <Field
          label="Hand the owner role to"
          hint="Only admins can be the owner. There is one owner."
        >
          {(control) => (
            <select
              {...control}
              value={id}
              onChange={(e) => setID(e.target.value)}
              required
            >
              <option value="">Choose an admin</option>
              {admins.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.email} ({u.idp_id})
                </option>
              ))}
            </select>
          )}
        </Field>
        <FormButtons>
          <Button type="submit" variant="danger">
            Change owner
          </Button>
        </FormButtons>
      </Form>
      {confirm && chosen && (
        <ConfirmDialog
          title="Change the owner?"
          confirmLabel="Change owner"
          change={save}
          input={chosen.id}
          onClose={() => setConfirm(false)}
        >
          <p>
            {chosen.email} ({chosen.idp_id}) then decides who sees the history.
            You lose this right, and you cannot take it back yourself.
          </p>
        </ConfirmDialog>
      )}
    </>
  )
}

type Props = { chosen: HistoryViewers; groups: Group[]; users: User[] }

function ViewersForm({ chosen, groups: allGroups, users: allUsers }: Props) {
  const save = useSaveHistoryViewers()
  const label = useGroupLabel()
  const [groups, setGroups] = useState(chosen.groups)
  const [users, setUsers] = useState(chosen.users)
  // A group can go away at the identity provider: it is not saved again.
  const known = (value: string[], all: { id: string }[]) =>
    value.filter((id) => all.some((a) => a.id === id))
  return (
    <Form
      onSubmit={() =>
        save.mutate({
          groups: known(groups, allGroups),
          users: known(users, allUsers),
        })
      }
    >
      <Choices
        label="Groups"
        options={allGroups.map((g) => ({ value: g.id, label: label(g.id) }))}
        value={groups}
        onChange={setGroups}
        empty="No groups yet."
      />
      <Choices
        label="People"
        options={allUsers
          .filter((u) => !u.is_owner)
          .map((u) => ({ value: u.id, label: `${u.email} (${u.idp_id})` }))}
        value={users}
        onChange={setUsers}
        empty="No other people yet."
      />
      {save.error && <Alert>{save.error.message}</Alert>}
      <Status>{save.isSuccess && 'Saved.'}</Status>
      <FormButtons>
        <Button type="submit" disabled={save.isPending}>
          Save history access
        </Button>
      </FormButtons>
    </Form>
  )
}
