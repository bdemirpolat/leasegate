import { useState } from 'react'
import {
  idpKindLabels,
  useAddIdP,
  useIdPs,
  useSetIdPEnabled,
  useSyncIdP,
  useUpdateIdP,
  type IdP,
} from '../../api/idps'
import { Alert } from '../../components/Alert'
import { Badge } from '../../components/Badge'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Dialog } from '../../components/Dialog'
import { FormButtons } from '../../components/Form'
import { IdPForm } from '../../components/IdPForm'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { TimeAgo } from '../../components/Time'

type Props = {
  /** The IdP the admin is logged in with. It cannot be turned off. */
  ownID: string
  redirectBase: string
}

/** Admins connect, change and turn off identity providers. */
export function IdPsPage({ ownID, redirectBase }: Props) {
  const idps = useIdPs()
  const [open, setOpen] = useState<IdP | 'new'>()
  const close = () => setOpen(undefined)
  return (
    <Page
      title="Identity providers"
      actions={
        <Button onClick={() => setOpen('new')}>Add identity provider</Button>
      }
    >
      <InfoBox>
        An identity provider is where your people log in, for example Microsoft
        Entra ID or Google Workspace. leasegate never sees their passwords. Each
        provider has its own login button, users and groups. The same person in
        two providers is two users here.
      </InfoBox>
      <Loaded query={idps}>
        {(list) => (
          <Table columns={['Name', 'Type', '']}>
            {list.map((idp) => (
              <Row
                key={idp.id}
                idp={idp}
                own={idp.id === ownID}
                onEdit={() => setOpen(idp)}
              />
            ))}
          </Table>
        )}
      </Loaded>
      {open === 'new' && <AddIdP redirectBase={redirectBase} onDone={close} />}
      {open && open !== 'new' && (
        <EditIdP idp={open} redirectBase={redirectBase} onDone={close} />
      )}
    </Page>
  )
}

type RowProps = { idp: IdP; own: boolean; onEdit: () => void }

function Row({ idp, own, onEdit }: RowProps) {
  const [confirming, setConfirming] = useState(false)
  const setEnabled = useSetIdPEnabled(idp.id)
  return (
    <tr>
      <td>
        <strong>{idp.name}</strong>
        <Badge muted={!idp.enabled}>{idp.enabled ? 'On' : 'Off'}</Badge>
        <Muted>{idp.id}</Muted>
        {own && <Muted>You are logged in with this one.</Muted>}
      </td>
      <td>
        {idp.kind === 'password' ? 'Built in' : idpKindLabels[idp.kind]}
        <Muted>{idp.tenant_id ?? idp.domain ?? idp.issuer}</Muted>
        {idp.syncs && idp.enabled && <GroupSync idp={idp} />}
      </td>
      <td>
        {idp.kind === 'password' ? (
          <Muted>Set on the server with LEASEGATE_PASSWORD_LOGIN.</Muted>
        ) : (
          <FormButtons>
            <Button
              variant="secondary"
              aria-label={`Edit ${idp.name}`}
              onClick={onEdit}
            >
              Edit
            </Button>
            {!own && (
              <Button
                variant={idp.enabled ? 'danger' : 'secondary'}
                aria-label={`Turn ${idp.enabled ? 'off' : 'on'} ${idp.name}`}
                disabled={setEnabled.isPending}
                onClick={() =>
                  idp.enabled ? setConfirming(true) : setEnabled.mutate(true)
                }
              >
                {idp.enabled ? 'Turn off' : 'Turn on'}
              </Button>
            )}
          </FormButtons>
        )}
        {setEnabled.error && !confirming && (
          <Alert>{setEnabled.error.message}</Alert>
        )}
        {confirming && (
          <ConfirmDialog
            title={`Turn off ${idp.name}?`}
            confirmLabel="Turn off"
            change={setEnabled}
            input={false}
            onClose={() => setConfirming(false)}
          >
            <p>
              Its users are logged out now and cannot log in. Their temporary
              database users are removed.
            </p>
          </ConfirmDialog>
        )}
      </td>
    </tr>
  )
}

/** When the groups were read, and the button to read them now. */
function GroupSync({ idp }: { idp: IdP }) {
  const sync = useSyncIdP(idp.id)
  const error = sync.error?.message ?? idp.sync_error
  return (
    <>
      <Muted>
        {idp.synced_at ? (
          <>
            Groups read <TimeAgo iso={idp.synced_at} />.
          </>
        ) : (
          'Groups not read yet.'
        )}
      </Muted>
      <Button
        variant="secondary"
        aria-label={`Sync groups of ${idp.name} now`}
        disabled={sync.isPending}
        onClick={() => sync.mutate()}
      >
        {sync.isPending ? 'Syncing…' : 'Sync now'}
      </Button>
      {error && <Alert>{error}</Alert>}
    </>
  )
}

type FormProps = { redirectBase: string; onDone: () => void }

function AddIdP({ redirectBase, onDone }: FormProps) {
  const add = useAddIdP()
  return (
    <Dialog title="Add identity provider" onClose={onDone} easyClose={false}>
      <IdPForm
        redirectBase={redirectBase}
        error={add.error?.message}
        pending={add.isPending}
        submitLabel="Add"
        onSubmit={(input) => add.mutate(input, { onSuccess: onDone })}
        onCancel={onDone}
      />
    </Dialog>
  )
}

function EditIdP({ idp, redirectBase, onDone }: FormProps & { idp: IdP }) {
  const update = useUpdateIdP(idp.id)
  return (
    <Dialog title={`Edit ${idp.name}`} onClose={onDone} easyClose={false}>
      <IdPForm
        idp={idp}
        redirectBase={redirectBase}
        error={update.error?.message}
        pending={update.isPending}
        submitLabel="Save"
        onSubmit={({
          name,
          client_id,
          client_secret,
          admin_email,
          service_account,
        }) =>
          update.mutate(
            { name, client_id, client_secret, admin_email, service_account },
            { onSuccess: onDone },
          )
        }
        onCancel={onDone}
      />
    </Dialog>
  )
}
