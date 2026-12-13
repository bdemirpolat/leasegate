import { useState } from 'react'
import {
  useInviteUser,
  useResetAuthenticator,
  useResetLogin,
  useSetAdmin,
  useSetUserEnabled,
  useUsers,
  type Invite,
  type User,
} from '../../api/users'
import { Badge } from '../../components/Badge'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Alert } from '../../components/Alert'
import { CopyField } from '../../components/CopyField'
import { Dialog } from '../../components/Dialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'

type Props = { ownID: string; passwordLogin: boolean }

/** Everyone who has logged in. Nobody can change their own account. */
export function UsersPage({ ownID, passwordLogin }: Props) {
  const users = useUsers()
  const [adding, setAdding] = useState(false)
  return (
    <Page
      title="Users"
      actions={
        passwordLogin && (
          <Button onClick={() => setAdding(true)}>Add person</Button>
        )
      }
    >
      <InfoBox>
        {passwordLogin
          ? 'People with a password account are added here. People of an identity provider appear after their first login.'
          : 'Everyone who has logged in once is here. You cannot add people: they come from your identity provider.'}{' '}
        The authenticator is the phone app for 6-digit codes.
      </InfoBox>
      {adding && <AddPerson onClose={() => setAdding(false)} />}
      <Loaded query={users}>
        {(list) => (
          <Table columns={['User', 'Identity provider', 'Authenticator', '']}>
            {list.map((u) => (
              <Row key={u.id} user={u} own={u.id === ownID} />
            ))}
          </Table>
        )}
      </Loaded>
    </Page>
  )
}

function Row({ user, own }: { user: User; own: boolean }) {
  const [open, setOpen] = useState<'admin' | 'reset' | 'link' | 'off'>()
  const close = () => setOpen(undefined)
  const setAdmin = useSetAdmin(user.id)
  const reset = useResetAuthenticator(user.id)
  const setEnabled = useSetUserEnabled(user.id)
  const local = user.idp_id === 'local'
  const adminLabel = user.is_admin ? 'Remove admin' : 'Make admin'
  const who = `${user.email} (${user.idp_id})`
  return (
    <tr>
      <td>
        <strong>{user.name || user.email}</strong>
        {user.is_admin && <Badge>{user.is_owner ? 'Owner' : 'Admin'}</Badge>}
        {user.off && <Badge muted>Off</Badge>}
        {user.invited && !user.off && <Badge muted>Invited</Badge>}
        <Muted>{user.email}</Muted>
      </td>
      <td>{user.idp_id}</td>
      <td>{user.has_authenticator ? 'Connected' : 'Not connected'}</td>
      <td>
        {own ? (
          <Muted>This is you.</Muted>
        ) : user.is_owner ? (
          <Muted>Only the owner can change this.</Muted>
        ) : (
          <FormButtons>
            <Button
              variant="secondary"
              aria-label={`${adminLabel}: ${who}`}
              onClick={() => setOpen('admin')}
            >
              {adminLabel}
            </Button>
            {local && (
              <>
                <Button
                  variant="secondary"
                  aria-label={`New login link: ${who}`}
                  onClick={() => setOpen('link')}
                >
                  New login link
                </Button>
                <Button
                  variant={user.off ? 'secondary' : 'danger'}
                  aria-label={`Turn ${user.off ? 'on' : 'off'}: ${who}`}
                  onClick={() => setOpen('off')}
                >
                  Turn {user.off ? 'on' : 'off'}
                </Button>
              </>
            )}
            {user.has_authenticator && !local && (
              <Button
                variant="danger"
                aria-label={`Reset authenticator: ${who}`}
                onClick={() => setOpen('reset')}
              >
                Reset authenticator
              </Button>
            )}
          </FormButtons>
        )}
        {open === 'admin' && (
          <ConfirmDialog
            title={`${adminLabel}?`}
            confirmLabel={adminLabel}
            change={setAdmin}
            input={!user.is_admin}
            onClose={close}
          >
            <p>
              {who}{' '}
              {user.is_admin
                ? 'can no longer change databases, policies and users.'
                : 'can change all databases, policies and users.'}
            </p>
          </ConfirmDialog>
        )}
        {open === 'link' && <NewLink user={user} onClose={close} />}
        {open === 'off' && (
          <ConfirmDialog
            title={`Turn ${user.off ? 'on' : 'off'} ${user.email}?`}
            confirmLabel={user.off ? 'Turn on' : 'Turn off'}
            change={setEnabled}
            input={user.off}
            onClose={close}
          >
            <p>
              {user.off
                ? `${who} can log in again.`
                : `${who} is logged out now and cannot log in. Their temporary database users and agent keys are removed.`}
            </p>
          </ConfirmDialog>
        )}
        {open === 'reset' && (
          <ConfirmDialog
            title="Reset authenticator app?"
            confirmLabel="Reset"
            change={reset}
            input={undefined}
            onClose={close}
          >
            <p>
              {who} must connect an app again before they can approve steps that
              need a code.
            </p>
          </ConfirmDialog>
        )}
      </td>
    </tr>
  )
}

/** The link is shown once, so only the Done button closes the dialog. */
function LinkDone({
  invite,
  onClose,
}: {
  invite: Invite
  onClose: () => void
}) {
  return (
    <>
      <p>
        Send this link to the person. It works once, for 72 hours, and is not
        shown again.
      </p>
      <CopyField label="Login link" value={invite.link} />
      <FormButtons>
        <Button onClick={onClose}>Done</Button>
      </FormButtons>
    </>
  )
}

function AddPerson({ onClose }: { onClose: () => void }) {
  const invite = useInviteUser()
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  return (
    <Dialog title="Add person" onClose={onClose} easyClose={false}>
      {invite.data ? (
        <LinkDone invite={invite.data} onClose={onClose} />
      ) : (
        <Form
          onSubmit={() =>
            invite.mutate({ email: email.trim(), name: name.trim() })
          }
        >
          <Field label="Email">
            {(control) => (
              <input
                {...control}
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                required
                maxLength={300}
                autoFocus
              />
            )}
          </Field>
          <Field label="Name">
            {(control) => (
              <input
                {...control}
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
                maxLength={100}
              />
            )}
          </Field>
          {invite.error && <Alert>{invite.error.message}</Alert>}
          <FormButtons>
            <Button type="submit" disabled={invite.isPending}>
              Make login link
            </Button>
            <Button variant="secondary" onClick={onClose}>
              Cancel
            </Button>
          </FormButtons>
        </Form>
      )}
    </Dialog>
  )
}

function NewLink({ user, onClose }: { user: User; onClose: () => void }) {
  const reset = useResetLogin(user.id)
  return (
    <Dialog title="New login link" onClose={onClose} easyClose={false}>
      {reset.data ? (
        <LinkDone invite={reset.data} onClose={onClose} />
      ) : (
        <Form onSubmit={() => reset.mutate()}>
          <p>
            For a lost password or phone. {user.email} is logged out, and the
            old password, authenticator app and agent keys stop working.
          </p>
          {reset.error && <Alert>{reset.error.message}</Alert>}
          <FormButtons>
            <Button type="submit" variant="danger" disabled={reset.isPending}>
              Make new link
            </Button>
            <Button variant="secondary" onClick={onClose}>
              Cancel
            </Button>
          </FormButtons>
        </Form>
      )}
    </Dialog>
  )
}
