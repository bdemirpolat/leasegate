import { useState } from 'react'
import { ApiError } from '../../api/client'
import { useSaveCluster, type Cluster } from '../../api/clusters'
import {
  groupHint,
  groupOptions,
  useGroupLabel,
  useGroups,
} from '../../api/groups'
import { useIdPs } from '../../api/idps'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Checkbox, Choices } from '../../components/Choices'
import { Dialog } from '../../components/Dialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { Muted } from '../../components/Muted'
import styles from './ClusterForm.module.css'

type Props = {
  /** The database to change, or undefined for a new one. */
  cluster?: Cluster
  onClose: () => void
}

export function ClusterForm({ cluster, onClose }: Props) {
  const adding = cluster === undefined
  const save = useSaveCluster(adding)
  const idps = useIdPs()
  const groups = useGroups()
  const [name, setName] = useState(cluster?.name ?? '')
  const [id, setID] = useState(cluster?.id ?? '')
  const [kind, setKind] = useState(cluster?.kind)
  const atlas = kind === 'atlas'
  const [uri, setURI] = useState('')
  const [writeURI, setWriteURI] = useState('')
  const [allowed, setAllowed] = useState(cluster?.allowed_idps ?? [])
  const [managers, setManagers] = useState(cluster?.managers ?? [])
  const [ownPassword, setOwnPassword] = useState(true)
  const [allowNoTLS, setAllowNoTLS] = useState(cluster?.no_tls ?? false)
  const tlsRefused =
    save.error instanceof ApiError && save.error.code === 'tls_required'
  // Saved, but with a step that is not done yet: stay open to show it.
  const saved = save.data?.saved === true
  const groupLabel = useGroupLabel()
  const managerOptions = groupOptions(groups.data, allowed, groupLabel)
  const error = save.error ?? idps.error ?? groups.error
  const loaded = idps.data !== undefined && groups.data !== undefined

  const submit = () =>
    save.mutate(
      {
        id,
        name: name.trim(),
        uri: uri.trim(),
        kind,
        write_uri: atlas && writeURI.trim() ? writeURI.trim() : undefined,
        allowed_idps: allowed,
        // Groups of an identity provider that was unchecked are dropped.
        managers: managers.filter((m) =>
          managerOptions.some((o) => o.value === m),
        ),
        keep_password: atlas || !ownPassword,
        allow_no_tls: allowNoTLS,
      },
      {
        onSuccess: (res) =>
          res.saved && !res.steps.some((s) => s.error) && onClose(),
      },
    )

  return (
    <Dialog
      title={adding ? 'Add database' : `Edit ${cluster.name}`}
      onClose={onClose}
      easyClose={false}
    >
      <Form onSubmit={submit}>
        <Field label="Name">
          {(control) => (
            <input
              {...control}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Shop production"
              required
              maxLength={60}
              autoComplete="off"
            />
          )}
        </Field>
        {adding && (
          <Field
            label="ID"
            hint="Small letters and digits. It cannot be changed later."
          >
            {(control) => (
              <input
                {...control}
                value={id}
                onChange={(e) => setID(e.target.value.trim().toLowerCase())}
                placeholder="shop"
                required
                pattern="[a-z0-9]+"
                title="Small letters and digits only"
                maxLength={30}
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </Field>
        )}
        {adding && (
          <Field
            label="Type"
            hint={
              atlas
                ? 'Atlas allows no new users over a connection. People and agents send queries, others approve them, and leasegate runs them. Nobody gets a temporary user or password.'
                : 'leasegate makes temporary users, and can also run approved queries.'
            }
          >
            {(control) => (
              <select
                {...control}
                value={kind ?? ''}
                onChange={(e) =>
                  setKind(e.target.value === 'atlas' ? 'atlas' : undefined)
                }
              >
                <option value="">MongoDB, self-hosted</option>
                <option value="atlas">MongoDB Atlas (queries only)</option>
              </select>
            )}
          </Field>
        )}
        <Field
          label={atlas ? 'Read connection string' : 'Connection string'}
          hint={
            !adding
              ? 'Leave empty to keep the current one.'
              : atlas
                ? 'A database user that can only read. Never an admin user. Stored encrypted.'
                : 'With a user that may create and remove users and roles. Stored encrypted.'
          }
        >
          {(control) => (
            <input
              {...control}
              type="password"
              value={uri}
              onChange={(e) => setURI(e.target.value)}
              placeholder={
                atlas
                  ? 'mongodb+srv://user:password@cluster.example.mongodb.net/'
                  : 'mongodb://user:password@host:27017/'
              }
              required={adding}
              maxLength={2000}
              autoComplete="new-password"
            />
          )}
        </Field>
        {atlas && (
          <Field
            label="Write connection string (optional)"
            hint={
              adding
                ? 'A user that can read and write, but not manage users. Without it, the database is read only.'
                : 'Goes together with a new read string. A new read string without it removes the write user.'
            }
          >
            {(control) => (
              <input
                {...control}
                type="password"
                value={writeURI}
                onChange={(e) => setWriteURI(e.target.value)}
                placeholder="mongodb+srv://user:password@cluster.example.mongodb.net/"
                required={false}
                maxLength={2000}
                autoComplete="new-password"
              />
            )}
          </Field>
        )}
        {!atlas && (adding || uri !== '') && (
          <div>
            <Checkbox
              label="Change this password to a random one (recommended)"
              checked={ownPassword}
              onChange={setOwnPassword}
            />
            <Muted>
              Then nobody knows it, also not you. The user needs the MongoDB
              action changeOwnPassword.
            </Muted>
          </div>
        )}
        {(tlsRefused || cluster?.no_tls) && (
          <div>
            <Checkbox
              label="Allow a connection without TLS"
              checked={allowNoTLS}
              onChange={setAllowNoTLS}
            />
            <Muted>
              Warning: passwords and data then travel unencrypted. Anyone on the
              network between leasegate and the database can read them.
            </Muted>
          </div>
        )}
        <Choices
          label="Identity providers"
          options={(idps.data ?? []).map((p) => ({
            value: p.id,
            label: p.name,
          }))}
          value={allowed}
          onChange={setAllowed}
          hint="Only users of these can ask for access and approve."
        />
        <Choices
          label="Managers"
          options={managerOptions}
          value={managers}
          onChange={setManagers}
          empty="No groups yet. A group appears after a member has logged in once."
          hint={`These groups may write policies for this database. Admins always may. ${groupHint}`}
        />
        {save.data?.steps.some((s) => s.error) && (
          <Alert>
            <div>
              {saved
                ? 'The database is saved, but one step is not done:'
                : 'The database was not saved, because a check failed:'}
              <ul className={styles.steps}>
                {save.data.steps.map((s) => (
                  <li key={s.name}>
                    {s.name}: {s.error ? `failed - ${s.error}` : 'OK'}
                  </li>
                ))}
              </ul>
            </div>
          </Alert>
        )}
        {error && <Alert>{error.message}</Alert>}
        <FormButtons>
          <Button
            type="submit"
            disabled={
              save.isPending || saved || allowed.length === 0 || !loaded
            }
          >
            {save.isPending ? 'Checking…' : 'Save'}
          </Button>
          <Button variant="secondary" onClick={onClose}>
            {saved ? 'Close' : 'Cancel'}
          </Button>
        </FormButtons>
      </Form>
    </Dialog>
  )
}
