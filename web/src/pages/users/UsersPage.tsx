import { useState } from 'react'
import {
  useResetAuthenticator,
  useSetAdmin,
  useUsers,
  type User,
} from '../../api/users'
import { Badge } from '../../components/Badge'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'

/** Everyone who has logged in. Nobody can change their own account. */
export function UsersPage({ ownID }: { ownID: string }) {
  const users = useUsers()
  return (
    <Page title="Users">
      <InfoBox>
        Everyone who has logged in once is here. You cannot add people: they
        come from your identity provider. The authenticator is the phone app for
        approvals that need a 6-digit code.
      </InfoBox>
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
  const [open, setOpen] = useState<'admin' | 'reset'>()
  const close = () => setOpen(undefined)
  const setAdmin = useSetAdmin()
  const reset = useResetAuthenticator()
  const adminLabel = user.is_admin ? 'Remove admin' : 'Make admin'
  const who = `${user.email} (${user.idp_id})`
  return (
    <tr>
      <td>
        <strong>{user.name || user.email}</strong>
        {user.is_admin && <Badge>Admin</Badge>}
        <Muted>{user.email}</Muted>
      </td>
      <td>{user.idp_id}</td>
      <td>{user.has_authenticator ? 'Connected' : 'Not connected'}</td>
      <td>
        {own ? (
          <Muted>This is you.</Muted>
        ) : (
          <FormButtons>
            <Button
              variant="secondary"
              aria-label={`${adminLabel}: ${who}`}
              onClick={() => setOpen('admin')}
            >
              {adminLabel}
            </Button>
            {user.has_authenticator && (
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
            input={{ id: user.id, is_admin: !user.is_admin }}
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
        {open === 'reset' && (
          <ConfirmDialog
            title="Reset authenticator app?"
            confirmLabel="Reset"
            change={reset}
            input={user.id}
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
