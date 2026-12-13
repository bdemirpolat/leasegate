import { useState } from 'react'
import { useRepairIdP, type LoginOption } from '../../api/setup'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CenteredCard } from '../../components/CenteredCard'
import { Field } from '../../components/Field'
import { Form } from '../../components/Form'

/** For when nobody can log in: change the client of an IdP with a token from the server. */
export function RepairPage({ idps }: { idps: LoginOption[] }) {
  const repair = useRepairIdP()
  const [token, setToken] = useState('')
  const [idpID, setIdPID] = useState(idps[0]?.id ?? '')
  const [clientID, setClientID] = useState('')
  const [clientSecret, setClientSecret] = useState('')

  if (repair.isSuccess) {
    return (
      <CenteredCard title="Saved">
        <p>
          The new client secret is saved. The token cannot be used again. Log in
          to check that it works.
        </p>
        <Button href="/">Log in</Button>
      </CenteredCard>
    )
  }
  return (
    <CenteredCard title="Repair login">
      <p>
        Run <code>leasegate repair-idp</code> on the server and enter the token
        it prints.
      </p>
      <Form
        onSubmit={() =>
          repair.mutate({
            token: token.trim(),
            idp_id: idpID,
            client_id: clientID.trim(),
            client_secret: clientSecret,
          })
        }
      >
        <Field label="Repair token">
          {(control) => (
            <input
              {...control}
              value={token}
              onChange={(e) => setToken(e.target.value)}
              required
              maxLength={100}
              autoComplete="off"
              spellCheck={false}
            />
          )}
        </Field>
        <Field label="Identity provider">
          {(control) => (
            <select
              {...control}
              value={idpID}
              onChange={(e) => setIdPID(e.target.value)}
              required
            >
              {idps.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label="Client ID" hint="Leave empty to keep the current one.">
          {(control) => (
            <input
              {...control}
              value={clientID}
              onChange={(e) => setClientID(e.target.value)}
              maxLength={300}
              autoComplete="off"
              spellCheck={false}
            />
          )}
        </Field>
        <Field label="New client secret">
          {(control) => (
            <input
              {...control}
              type="password"
              value={clientSecret}
              onChange={(e) => setClientSecret(e.target.value)}
              required
              maxLength={1000}
              autoComplete="new-password"
            />
          )}
        </Field>
        {repair.error && <Alert>{repair.error.message}</Alert>}
        <Button type="submit" disabled={repair.isPending}>
          Save
        </Button>
      </Form>
    </CenteredCard>
  )
}
