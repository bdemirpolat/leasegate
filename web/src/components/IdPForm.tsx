import { useState, type ReactNode } from 'react'
import {
  idpKindLabels,
  type AddIdPInput,
  type IdP,
  type IdPKind,
} from '../api/idps'
import { Alert } from './Alert'
import { Button } from './Button'
import { CopyField } from './CopyField'
import { Field } from './Field'
import { Form, FormButtons } from './Form'
import { Muted } from './Muted'

type Props = {
  /** The IdP to change. Its ID and kind stay as they are. */
  idp?: IdP
  redirectBase: string
  error?: ReactNode
  pending: boolean
  submitLabel: string
  onSubmit: (input: AddIdPInput) => void
  onCancel?: () => void
}

function isKind(v: string): v is IdPKind {
  return v in idpKindLabels
}

/** Connects an identity provider (setup, admin page) or changes one. */
export function IdPForm({
  idp,
  redirectBase,
  error,
  pending,
  submitLabel,
  onSubmit,
  onCancel,
}: Props) {
  const [name, setName] = useState(idp?.name ?? '')
  const [id, setID] = useState(idp?.id ?? '')
  const [kind, setKind] = useState<IdPKind>(
    idp && idp.kind !== 'password' ? idp.kind : 'entra',
  )
  const [tenantID, setTenantID] = useState('')
  const [domain, setDomain] = useState('')
  const [issuer, setIssuer] = useState('')
  const [clientID, setClientID] = useState(idp?.client_id ?? '')
  const [clientSecret, setClientSecret] = useState('')
  const [serviceAccount, setServiceAccount] = useState('')
  const [adminEmail, setAdminEmail] = useState(idp?.admin_email ?? '')
  const adding = idp === undefined
  const google = kind === 'google'
  // Both or neither when there is no key yet.
  const hasKey = idp?.syncs === true

  function submit() {
    onSubmit({
      id,
      name: name.trim(),
      kind,
      tenant_id: kind === 'entra' ? tenantID.trim() : undefined,
      domain: kind === 'google' ? domain.trim() : undefined,
      issuer: kind === 'oidc' ? issuer.trim() : undefined,
      client_id: clientID.trim(),
      client_secret: clientSecret,
      service_account: google ? serviceAccount.trim() || undefined : undefined,
      admin_email: google ? adminEmail.trim() || undefined : undefined,
    })
  }

  return (
    <Form onSubmit={submit}>
      {error && <Alert>{error}</Alert>}
      <Field label="Name" hint="Shown on the login button.">
        {(control) => (
          <input
            {...control}
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Acme"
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
              placeholder="acme"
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
      <CopyField
        label="Redirect URI"
        hint="Add this URI to the app in your identity provider."
        value={redirectBase + id}
        disabled={id === ''}
      />
      {adding && (
        <Field label="Identity provider">
          {(control) => (
            <select
              {...control}
              value={kind}
              onChange={(e) => {
                if (isKind(e.target.value)) setKind(e.target.value)
              }}
            >
              {Object.entries(idpKindLabels).map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </select>
          )}
        </Field>
      )}
      {adding && kind === 'entra' && (
        <Field label="Tenant ID" hint="Directory (tenant) ID from Entra.">
          {(control) => (
            <input
              {...control}
              value={tenantID}
              onChange={(e) => setTenantID(e.target.value)}
              placeholder="00000000-0000-0000-0000-000000000000"
              required
              pattern="\s*[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\s*"
              title="The ID with 36 characters, not a domain"
              spellCheck={false}
            />
          )}
        </Field>
      )}
      {adding && kind === 'google' && (
        <Field
          label="Workspace domain"
          hint="Only accounts in this domain can log in."
        >
          {(control) => (
            <input
              {...control}
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              placeholder="example.com"
              required
              spellCheck={false}
            />
          )}
        </Field>
      )}
      {adding && kind === 'oidc' && (
        <Field label="Issuer URL">
          {(control) => (
            <input
              {...control}
              type="url"
              value={issuer}
              onChange={(e) => setIssuer(e.target.value)}
              placeholder="https://login.example.com"
              required
              maxLength={500}
              spellCheck={false}
            />
          )}
        </Field>
      )}
      <Field label="Client ID">
        {(control) => (
          <input
            {...control}
            value={clientID}
            onChange={(e) => setClientID(e.target.value)}
            required
            maxLength={300}
            autoComplete="off"
            spellCheck={false}
          />
        )}
      </Field>
      <Field
        label="Client secret"
        hint={
          adding
            ? 'Stored encrypted.'
            : 'Leave empty to keep the current one. After a change, test the login in a private window before you log out.'
        }
      >
        {(control) => (
          <input
            {...control}
            type="password"
            value={clientSecret}
            onChange={(e) => setClientSecret(e.target.value)}
            required={adding}
            maxLength={1000}
            autoComplete="new-password"
          />
        )}
      </Field>
      {kind === 'entra' && (
        <Muted>
          To read groups, the app also needs the Microsoft Graph application
          permissions GroupMember.Read.All and User.Read.All, with admin
          consent.
        </Muted>
      )}
      {google && (
        <>
          <Field
            label="Service account key (optional)"
            hint={
              hasKey
                ? 'Leave empty to keep the current one.'
                : 'The JSON key file, to read groups. The account needs domain-wide delegation for the Directory API scopes group.readonly, group.member.readonly and user.readonly. Stored encrypted.'
            }
          >
            {(control) => (
              <textarea
                {...control}
                value={serviceAccount}
                onChange={(e) => setServiceAccount(e.target.value)}
                required={!hasKey && adminEmail !== ''}
                rows={4}
                maxLength={10000}
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </Field>
          <Field
            label="Workspace admin email"
            hint="Group sync reads the directory as this admin."
          >
            {(control) => (
              <input
                {...control}
                type="email"
                value={adminEmail}
                onChange={(e) => setAdminEmail(e.target.value)}
                required={serviceAccount !== ''}
                maxLength={300}
                autoComplete="off"
              />
            )}
          </Field>
        </>
      )}
      <FormButtons>
        <Button type="submit" disabled={pending}>
          {pending ? 'Checking…' : submitLabel}
        </Button>
        {onCancel && (
          <Button variant="secondary" onClick={onCancel}>
            Cancel
          </Button>
        )}
      </FormButtons>
    </Form>
  )
}
